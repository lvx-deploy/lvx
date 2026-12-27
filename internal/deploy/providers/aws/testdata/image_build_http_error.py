import io, sys, urllib.error
ns = {'__name__': 'worker_under_test'}
exec(compile(sys.stdin.read(), 'image_build_worker.py', 'exec'), ns)
ns['cw_log'] = lambda *args, **kwargs: None
task = {}
ns['fail_task'](task, urllib.error.HTTPError('https://example.invalid', 401, 'Unauthorized', {}, io.BytesIO()))
assert task['status'] == 'FAILED'
assert task['error']['code'] == '401', task['error']
