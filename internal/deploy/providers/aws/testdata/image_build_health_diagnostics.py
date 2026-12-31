import contextlib, io, json, subprocess, sys, types, urllib.error
source = sys.stdin.read()
tasks = []
for case in ('exited', 'oom', 'timeout', 'inspect_unavailable', 'logs_unavailable', 'healthy'):
    ns = {'__name__': 'worker_under_test'}
    exec(compile(source, 'image_build_worker.py', 'exec'), ns)
    clock = [1000]
    ns['time'] = types.SimpleNamespace(time=lambda: clock[0], sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds))
    ns['HEALTH_MAX_WAIT'] = 65
    ns['HF_TOKEN'] = 'hf_test_secret'
    events, commands = [], []
    ns['cw_log'] = lambda event, **fields: events.append((event, fields))
    def docker_run(args, **kwargs):
        commands.append(args)
        assert kwargs['timeout'] == 10
        if args[1] == 'inspect':
            if case == 'inspect_unavailable':
                raise subprocess.TimeoutExpired(args, 10)
            state = {'Status': 'running', 'ExitCode': 0, 'OOMKilled': False}
            if case == 'exited':
                state.update(Status='exited', ExitCode=1, Error='runtime startup failed')
            if case == 'oom':
                state.update(Status='exited', ExitCode=137, OOMKilled=True)
            return subprocess.CompletedProcess(args, 0, json.dumps(state), '')
        assert args[1] == 'logs', args
        tail = int(args[args.index('--tail') + 1])
        assert 100 <= tail <= 1000
        if case == 'logs_unavailable':
            return subprocess.CompletedProcess(args, 1, 'Docker daemon unavailable', '')
        logs = '\n'.join(f'2026-10-27T00:00:00Z startup line {i}' for i in range(30))
        if case == 'exited':
            logs += '\n\x1b[31mValueError: max_num_seqs (256) exceeds available Mamba cache blocks (241) hf_test_secret\x1b[0m'
            # The server traceback alone exceeds both normal output limits.
            logs += '\n' + '\n'.join(f'RuntimeError: secondary error {i}' for i in range(5))
            logs += '\n' + '\n'.join(f'cleanup traceback frame {i} ' + 'x' * 110 for i in range(180))
        if case == 'timeout' and clock[0] == 1000:
            logs = 'EngineException: early failure hf_test_secret\n' + logs
        logs += '\n\x1b[31mValueError: unsupported model architecture hf_test_secret\x1b[0m'
        return subprocess.CompletedProcess(args, 0, '\n'.join(logs.splitlines()[-tail:]), '')
    ns['subprocess'].run = docker_run
    class Response:
        status = 200
        def __enter__(self): return self
        def __exit__(self, *args): pass
    def probe(*args, **kwargs):
        if case == 'healthy': return Response()
        raise urllib.error.HTTPError(args[0], 503, 'Service Unavailable', None, io.BytesIO(b'engine starting'))
    ns['urllib'].request.urlopen = probe
    try:
        ns['wait_for_health'](8000, '/health')
        assert case == 'healthy'
        assert not events  # Successful health checks do not produce failure logs.
        continue
    except ns['ContainerStartupError'] as exc:
        task = {'progress': {'step': 8, 'steps': 12, 'percent': 70, 'checklist': [
            {'step': 8, 'status': 'running', 'message': 'Waiting for health check'},
        ]}}
        # Run the production entry point too: converting this exception to a
        # string before fail_task would discard its diagnostics.
        ns['instance_id'] = lambda: 'i-test'
        ns['read_task'] = lambda: task
        ns['write_heartbeat'] = lambda *args: None
        ns['heartbeat_loop'] = lambda *args: contextlib.nullcontext()
        saved = []
        ns['write_task'] = lambda task: saved.append(json.loads(json.dumps(task)))
        def fail_build(*args): raise exc
        ns['build_task'] = fail_build
        try:
            ns['main']()
            raise AssertionError('Failed build did not exit')
        except SystemExit as exit:
            assert exit.code == 1
        assert saved[-1]['error']['diagnostics'] == task['error']['diagnostics']
        assert saved[-1]['error']['code'] == task['error']['code']
        assert saved[-1]['error']['summary'] == task['error']['summary']
        assert saved[-1]['progress']['checklist'][0]['status'] == 'running'
        assert saved[-1]['progress']['step'] == 8
    diagnostics = '\n'.join(task['error']['diagnostics'])
    assert task['status'] == 'FAILED'
    assert any(event == 'health.wait.failed' for event, fields in events)
    assert 'hf_test_secret' not in json.dumps(task)
    assert 'hf_test_secret' not in json.dumps(events)
    for event, fields in events:
        if event == 'container.logs':
            assert len(fields['output'].splitlines()) <= 100
            assert len(fields['output'].encode()) <= 12000
    if case == 'exited':
        assert diagnostics.count('Mamba cache blocks (241) [REDACTED]') == 1
        assert 'secondary error 0' not in diagnostics
        assert 'cleanup traceback frame 179' in diagnostics
        assert 'Mamba' not in next(f['output'] for name, f in events if name == 'container.logs')
        assert any('Mamba' in str(f['diagnostics']) for name, f in events if name == 'health.wait.failed')
    if case == 'timeout':
        assert diagnostics.count('EngineException: early failure [REDACTED]') == 1
    assert '\x1b' not in diagnostics
    if case in ('exited', 'oom'):
        assert clock[0] == 1000, 'A stopped container must fail before the health timeout'
        assert 'stopped before becoming healthy' in task['error']['message']
        assert 'exit code: ' + ('137' if case == 'oom' else '1') in diagnostics
        assert task['error']['container']['status'] == 'exited'
        assert task['error']['container']['exit_code'] == (137 if case == 'oom' else 1)
        if case == 'oom':
            assert 'OOM killed: true' in diagnostics
            assert task['error']['code'] == 'image_build.container_oom'
            assert task['error']['summary'] == 'Inference container was OOM-killed (exit code 137)'
            assert task['error']['container']['oom_killed'] is True
        else:
            assert 'Docker error: runtime startup failed' in diagnostics
            assert task['error']['code'] == 'image_build.container_exited'
            assert task['error']['summary'] == 'Inference container exited with code 1 (OOM-killed: no)'
            assert task['error']['container']['oom_killed'] is False
    else:
        assert 'health check timed out' in task['error']['message']
        assert task['error']['code'] == 'image_build.health_timeout'
        assert task['error']['summary'] == 'Inference container did not become healthy before the timeout'
        assert 'Last health check: HTTP Error 503' in diagnostics
        assert 'engine starting' in diagnostics
        assert any('--since' in cmd for cmd in commands), 'Startup logs must be collected during the wait'
        assert any(event == 'health.wait.progress' for event, fields in events)
    if case == 'inspect_unavailable': assert 'Container state unavailable:' in diagnostics
    if case == 'logs_unavailable':
        assert 'Container logs unavailable: Docker daemon unavailable' in diagnostics
    else:
        assert 'ValueError: unsupported model architecture [REDACTED]' in diagnostics
        assert 'startup line 0\n' not in diagnostics, 'Old non-exception lines should stay out of state'
        assert any(event == 'container.logs' for event, fields in events)
    assert len(ns['diagnostic_text']('é' * 20000).encode('utf-8')) <= 12000
    tasks.append(task)
print(json.dumps(tasks))
