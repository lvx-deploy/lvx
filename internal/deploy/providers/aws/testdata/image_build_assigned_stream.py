import contextlib, copy, json, subprocess, sys
source = sys.stdin.read()
seen_streams = set()
for task in json.loads(sys.argv[1]):
    assigned = task['log_stream_name']
    assert assigned not in seen_streams
    seen_streams.add(assigned)
    ns = {'__name__': 'worker_under_test'}
    exec(compile(source, 'image_build_worker.py', 'exec'), ns)
    ns['log_stream'] = assigned  # LVX_LOG_STREAM passed to boot userdata
    ns['image_id'] = task['image_id']
    # The worker must select task metadata even if its initial stream differs.
    writes = []
    creates = []
    def aws_run(args, **kwargs):
        stream = args[args.index('--log-stream-name') + 1]
        if 'put-log-events' in args:
            event = json.loads(args[args.index('--log-events') + 1])[0]
            writes.append((stream, json.loads(event['message'])['event']))
        elif 'create-log-stream' in args:
            creates.append(stream)
        else:
            raise AssertionError(args)
        return subprocess.CompletedProcess(args, 0, '{}', '')
    ns['subprocess'].run = aws_run
    ns['instance_id'] = lambda: 'i-test'
    ns['read_task'] = lambda: task
    ns['write_heartbeat'] = lambda *args: None
    ns['heartbeat_loop'] = lambda *args: contextlib.nullcontext()
    ns['write_task'] = lambda *args: None
    ns['build_task'] = lambda *args: ns['cw_log']('build.succeeded')
    before = copy.deepcopy(task)
    ns['main']()
    assert task == before, (task, before)  # Python must not increment the attempt
    assert writes and all(stream == assigned for stream, event in writes), writes
    assert creates == [assigned], creates
    assert any(event == 'task.claimed' for stream, event in writes), writes
    assert any(event == 'build.succeeded' for stream, event in writes), writes
    # An already-RUNNING task must configure the assigned stream unconditionally.
    ns['log_stream'] = 'wrong-stream'
    ns['configure_task_logging'](task)
    ns['cw_log']('build.progress')
    assert writes[-1] == (assigned, 'build.progress'), writes
assert len(seen_streams) == 3
