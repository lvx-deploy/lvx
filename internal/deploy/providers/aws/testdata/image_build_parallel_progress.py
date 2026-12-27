import copy, json, subprocess, sys, types
source = sys.stdin.read()
all_progress = []
for case in ('copy_first', 'pull_first', 'hugging_face', 'hugging_face_upload_first', 'copy_failed'):
    fresh_model = case.startswith('hugging_face')
    ns = {'__name__': 'worker_under_test'}
    exec(compile(source, 'image_build_worker.py', 'exec'), ns)
    snapshots, ticks = [], [0]
    ns['cw_log'] = lambda *args, **kwargs: None
    ns['write_task'] = lambda task: snapshots.append(copy.deepcopy(task['progress']))
    ns['manifest_exists'] = lambda model_id: not fresh_model
    ns['os'] = types.SimpleNamespace(
        makedirs=lambda *args, **kwargs: None,
        path=types.SimpleNamespace(getsize=lambda *args: 123),
    )
    ns['shutil'] = types.SimpleNamespace(rmtree=lambda *args, **kwargs: None)
    ns['download_hf_model'] = lambda *args: None
    ns['install_model_from_local'] = lambda: None
    class Thread:
        def __init__(self, done_at): self.done_at = done_at
        def is_alive(self): return ticks[0] < self.done_at
        def join(self, timeout=None):
            ticks[0] = max(ticks[0], self.done_at) if timeout is None else ticks[0] + 1
    def background(fn, *args):
        name = fn.__name__
        if name == 'pull_runtime_image': done_at = 2 if case == 'pull_first' else 4
        elif name == 'sync_model_from_s3': done_at = 4 if case == 'pull_first' else 2
        else:
            assert name == 'upload_model_to_s3', name
            done_at = 2 if case == 'hugging_face_upload_first' else 8
        error = RuntimeError('copy failed') if case == 'copy_failed' and name == 'sync_model_from_s3' else None
        return Thread(done_at), {'error': error, 'value': None}
    ns['start_background'] = background
    ns['subprocess'].run = lambda args, **kwargs: subprocess.CompletedProcess(args, 0, '', '')
    health_seen = []
    def health(*args):
        current = {s['step']: s for s in snapshots[-1]['checklist']}
        assert current[2]['status'] == 'completed'
        assert current[4]['status'] == ('skipped' if fresh_model else 'completed')
        expected_upload = {'hugging_face': 'running', 'hugging_face_upload_first': 'completed'}
        assert current[6]['status'] == expected_upload.get(case, 'skipped')
        health_seen.append(True)
    ns['wait_for_health'] = health
    class StopAfterPreparation(Exception): pass
    launchers = []
    ns['install_lvx_auth'] = lambda *args: None
    def stop_after_launcher(argv):
        launchers.append(list(argv))
        raise StopAfterPreparation()
    ns['install_service_container_launcher'] = stop_after_launcher
    task = {'model_id': 'mdl-test', 'image_id': 'img-test', 'destination': {'ami': {
        'cached_image_uri': 'test-runtime', 'model_s3_prefix': 'models/mdl-test',
        'model_acquisition': 'hugging_face' if fresh_model else 's3_cached',
        'model_source': {'hugging_face': {'repo_id': 'org/model'}},
    }}}
    try:
        ns['build_task'](task, 'i-test')
        raise AssertionError('Expected to stop before AMI creation')
    except StopAfterPreparation:
        assert case != 'copy_failed'
    except RuntimeError as exc:
        assert case == 'copy_failed' and str(exc) == 'copy failed', exc
    activities = [p.get('activity', '') for p in snapshots]
    container_gate = 'before starting the inference container…'
    if fresh_model:
        assert f'Waiting for runtime image pull {container_gate}' in activities
        waits_for_upload = 'Waiting for model upload to project storage before baking the launch image…' in activities
        assert waits_for_upload == (case == 'hugging_face')
    else:
        assert f'Waiting for runtime image pull and staged model copy {container_gate}' in activities
        if case != 'copy_failed':
            remaining = 'staged model copy' if case == 'pull_first' else 'runtime image pull'
            assert f'Waiting for {remaining} {container_gate}' in activities, activities
    upload_completed_during_pull = False
    for p in snapshots:
        steps = {s['step']: s for s in p['checklist']}
        if steps.get(6, {}).get('status') == 'skipped' and 'staged model copy' in p.get('activity', ''):
            assert steps[4]['status'] == 'running'
        if steps.get(6, {}).get('status') == 'completed' and steps[2]['status'] == 'running':
            upload_completed_during_pull = True
    assert upload_completed_during_pull == (case == 'hugging_face_upload_first')
    final = {s['step']: s for s in snapshots[-1]['checklist']}
    if case == 'copy_failed':
        assert final[4]['status'] == 'running', 'Failed copy must never be marked completed'
        assert not health_seen
        assert not launchers
    else:
        assert health_seen
        assert len(launchers) == 1
        assert launchers[0][launchers[0].index('--restart') + 1] == 'no'
        assert final[6]['status'] == ('completed' if fresh_model else 'skipped')
    all_progress.append(snapshots[-1])
print(json.dumps(all_progress))
