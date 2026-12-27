import os, shlex, stat, sys, tempfile
source = sys.stdin.read()
ns = {'__name__': 'worker_under_test'}
exec(compile(source, 'image_build_worker.py', 'exec'), ns)
build_argv = [
    'docker', 'run', '-d', '--name', 'lvx-srv', '--restart', 'no',
    '-p', '127.0.0.1:8000:8000', '-v', '/opt/lvx/model:/opt/lvx/model:ro',
    '-e', 'VALUE=with spaces', '--gpus', 'all', 'runtime:image', '/opt/lvx/model',
]
want = list(build_argv)
want[want.index('--restart') + 1] = 'always'
assert ns['service_container_run_argv'](build_argv) == want
assert build_argv[build_argv.index('--restart') + 1] == 'no'
try:
    ns['service_container_run_argv'](['docker', 'run', 'runtime:image'])
    raise AssertionError('missing --restart was accepted')
except RuntimeError as exc:
    assert 'missing --restart' in str(exc)
with tempfile.TemporaryDirectory() as tmp:
    path = os.path.join(tmp, 'bin', 'run-inference-container')
    ns['install_service_container_launcher'](build_argv, path)
    body = open(path, encoding='utf-8').read()
    assert body.startswith('#!/bin/bash\nset -euo pipefail\nexec '), body
    exec_line = body.splitlines()[2]
    assert shlex.split(exec_line.removeprefix('exec ')) == want
    assert os.stat(path).st_mode & stat.S_IXUSR
