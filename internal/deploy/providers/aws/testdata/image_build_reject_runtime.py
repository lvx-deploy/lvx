import sys
source = sys.stdin.read()
ns = {'__name__': 'worker_under_test'}
exec(compile(source, 'image_build_worker.py', 'exec'), ns)
start = ns['container_start_argv']
assert start({}, 'vllm', '/opt/lvx/model', 8000) == ['/opt/lvx/model']
assert start({'container_start_command': ['/custom/model']}, 'vllm', '/opt/lvx/model', 8000) == ['/custom/model']
for runtime in ('vllm-omni', 'other'):
    try:
        start({'container_start_command': ['vllm', 'serve', '--omni']}, runtime, '/opt/lvx/model', 8000)
        raise AssertionError(f'{runtime} explicit command bypassed runtime validation')
    except RuntimeError as exc:
        assert repr(runtime) in str(exc), exc
