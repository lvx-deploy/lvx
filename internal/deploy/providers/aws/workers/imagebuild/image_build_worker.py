import os
import sys
import json
import subprocess
import datetime
import time
import threading
import re
import shlex
import shutil
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

# Mirrors internal/defaults/defaults.go (ProductSlug, AWSControlPrefix, S3 keys).
PRODUCT_SLUG = 'lvx-deploy'
CONTROL_PATH_PREFIX = f'.{PRODUCT_SLUG}'
CONTROL_PREFIX = f'{CONTROL_PATH_PREFIX}/'


def model_manifest_key(model_id):
    return f'models/{model_id}/{CONTROL_PATH_PREFIX}/manifest.json'


def image_build_heartbeat_key(image_id):
    return f'{CONTROL_PREFIX}workers/image-build/{image_id}.json'


def lvx_auth_binary_key(arch):
    return f'{CONTROL_PREFIX}binaries/lvx-auth-{arch}'


bucket = os.environ['LVX_STAGING_BUCKET']
task_key = os.environ['LVX_TASK_KEY']
region = os.environ['LVX_REGION']
image_id = os.environ.get('LVX_IMAGE_ID') or ''
project_id = os.environ.get('LVX_PROJECT_ID') or ''
log_group = os.environ.get('LVX_LOG_GROUP', '')
log_stream = os.environ.get('LVX_LOG_STREAM', '')
HF_TOKEN = os.environ.get('HUGGING_FACE_TOKEN') or ''
LOCAL_MODEL_DIR = '/var/tmp/lvx-model'
MODEL_INSTALL_DIR = '/opt/lvx/model'
HF_BASE = 'https://huggingface.co'
IGNORE_EXTS = ('.msgpack', '.h5')
HF_DOWNLOAD_WORKERS = 4

HEARTBEAT_INTERVAL = 30
AMI_POLL_INTERVAL = 30
AMI_MAX_WAIT = 7200
HEALTH_POLL_INTERVAL = 10
HEALTH_MAX_WAIT = 1800
CONTAINER_LOG_INTERVAL = 30
CONTAINER_LOG_LINES = 100
# A secondary server traceback can bury the engine exception in a single poll.
CONTAINER_SCAN_LINES = 1000
TASK_READ_TIMEOUT = 600
WORKER_TIMEOUT = 3600
SERVICE_CONTAINER_LAUNCHER = '/opt/lvx/bin/run-inference-container'

_sequence_token = None
_elapsed_t0 = time.time()
_phase_t0 = None

_CLAIM_EVENTS = frozenset({'task.claim', 'task.claimed'})
_COMPLETE_SUFFIXES = ('.done', '.complete', '.failed', '.succeeded')
_TERMINAL_EVENTS = frozenset({
    'task.succeeded', 'task.failed', 'task.skip_ready',
    'build.succeeded', 'build.failed',
})


def set_log_stream(name):
    global log_stream, _sequence_token
    log_stream = name
    _sequence_token = None


def ensure_log_stream(name):
    if not log_group or not name:
        return
    subprocess.run([
        'aws', 'logs', 'create-log-stream',
        '--log-group-name', log_group,
        '--log-stream-name', name,
        '--region', region,
    ], check=False, capture_output=True, timeout=10)


def now():
    return datetime.datetime.utcnow().isoformat() + 'Z'


def format_duration(seconds):
    s = max(0, int(round(seconds)))
    if s < 60:
        return f'{s}s'
    m, sec = divmod(s, 60)
    if m < 60:
        return f'{m}m{sec}s' if sec else f'{m}m'
    h, m = divmod(m, 60)
    if m == 0 and sec == 0:
        return f'{h}h'
    if sec == 0:
        return f'{h}h{m}m'
    return f'{h}h{m}m{sec}s'


def _timing_fields(event, kwargs):
    """Attach elapsed/duration fields; mutate phase timers for start/complete events."""
    global _elapsed_t0, _phase_t0
    now_ts = time.time()
    fields = {}

    if event in _CLAIM_EVENTS:
        _elapsed_t0 = now_ts
        _phase_t0 = now_ts

    if _elapsed_t0 is not None:
        elapsed_s = max(0, int(round(now_ts - _elapsed_t0)))
        fields['elapsed_s'] = elapsed_s
        fields['elapsed'] = format_duration(elapsed_s)

    explicit_duration = 'duration_s' in kwargs or 'duration' in kwargs
    is_complete = event.endswith(_COMPLETE_SUFFIXES)
    if not explicit_duration and event not in _CLAIM_EVENTS:
        if is_complete and _phase_t0 is not None:
            duration_s = max(0, int(round(now_ts - _phase_t0)))
            fields['duration_s'] = duration_s
            fields['duration'] = format_duration(duration_s)
            _phase_t0 = None
        elif event in _TERMINAL_EVENTS and _elapsed_t0 is not None:
            duration_s = fields.get('elapsed_s', 0)
            fields['duration_s'] = duration_s
            fields['duration'] = format_duration(duration_s)

    if event.endswith('.start'):
        _phase_t0 = now_ts

    return fields


def cw_log(event, level='info', **kwargs):
    global _sequence_token
    if not log_group or not log_stream:
        return
    payload = {'level': level, 'event': event}
    payload.update(_timing_fields(event, kwargs))
    payload.update(kwargs)
    msg = json.dumps(payload)
    events = json.dumps([{'timestamp': int(time.time() * 1000), 'message': msg}])
    for _ in range(3):
        cmd = [
            'aws', 'logs', 'put-log-events',
            '--log-group-name', log_group,
            '--log-stream-name', log_stream,
            '--log-events', events,
            '--region', region,
        ]
        if _sequence_token:
            cmd += ['--sequence-token', _sequence_token]
        try:
            result = subprocess.run(cmd, check=False, capture_output=True, text=True, timeout=10)
        except Exception as exc:
            print(f'[cw_log] put-log-events failed: {exc}', flush=True)
            return
        if result.returncode == 0:
            try:
                out = json.loads(result.stdout or '{}')
                _sequence_token = out.get('nextSequenceToken') or _sequence_token
            except Exception:
                pass
            return
        err = result.stderr or result.stdout or ''
        if 'ResourceNotFoundException' in err:
            subprocess.run([
                'aws', 'logs', 'create-log-stream',
                '--log-group-name', log_group,
                '--log-stream-name', log_stream,
                '--region', region,
            ], check=False, capture_output=True, timeout=10)
            continue
        m = re.search(r'"expectedSequenceToken":\s*"([^"]+)"', err)
        if m:
            _sequence_token = m.group(1)
            continue
        print(f'[cw_log] put-log-events failed: {err}', flush=True)
        return


def put_s3_json(key, body):
    try:
        with open('/tmp/lvx-build-payload.json', 'w') as f:
            f.write(body)
        result = subprocess.run([
            'aws', 's3api', 'put-object',
            '--bucket', bucket,
            '--key', key,
            '--body', '/tmp/lvx-build-payload.json',
            '--content-type', 'application/json',
            '--region', region,
        ], check=False, capture_output=True, text=True, timeout=30)
        return result.returncode == 0
    except Exception:
        return False


def write_heartbeat(phase='BUILDING', message=''):
    if not image_id:
        return
    key = image_build_heartbeat_key(image_id)
    body = json.dumps({
        'worker_id': image_id,
        'updated_at': now(),
        'phase': phase,
        'message': message,
    })
    put_s3_json(key, body)


def read_task():
    result = subprocess.run(
        ['aws', 's3api', 'get-object',
         '--bucket', bucket,
         '--key', task_key,
         '--region', region,
         '/tmp/lvx-build-task.json'],
        capture_output=True, text=True, timeout=30
    )
    if result.returncode != 0:
        return None
    with open('/tmp/lvx-build-task.json') as f:
        return json.load(f)


def write_task(task):
    return put_s3_json(task_key, json.dumps(task))


def write_progress(task, prog):
    """Persist progress into build-task.json (single source of truth for image builds)."""
    if 'updated_at' not in prog:
        prog['updated_at'] = now()
    if task is not None:
        task['progress'] = prog
        task['updated_at'] = now()
        write_task(task)
    cw_log(
        'build.progress',
        phase=prog.get('phase', ''),
        percent=prog.get('percent', 0),
        step=prog.get('step', 0),
        steps=prog.get('steps', 0),
        message=prog.get('message', ''),
    )


# Stable image build checklist - same step indices on every build; paths emit skip milestones.
IMAGE_BUILD_STEP_COUNT = 12
STEP_RUNTIME = 2
STEP_HF_DOWNLOAD = 3
STEP_SYNC_MODEL = 4
STEP_HF_INSTALL = 5
STEP_STAGE_UPLOAD = 6
STEP_START_CONTAINER = 7
STEP_HEALTH = 8
STEP_PREP_AMI = 9
STEP_LVX_AUTH = 10
STEP_CREATE_AMI = 11
STEP_WAIT_AMI = 12

IMAGE_BUILD_STEP_NAMES = {
    STEP_RUNTIME: 'Pulling runtime image',
    STEP_HF_DOWNLOAD: 'Downloading model from Hugging Face',
    STEP_HF_INSTALL: 'Installing model artifacts for container',
    STEP_SYNC_MODEL: 'Copying staged model onto build worker for bake',
    STEP_STAGE_UPLOAD: 'Persisting model to project storage',
    STEP_START_CONTAINER: 'Starting inference container',
    STEP_HEALTH: 'Waiting for health check',
    STEP_PREP_AMI: 'Preparing container for launch image',
    STEP_LVX_AUTH: 'Installing lvx-auth sidecar',
    STEP_CREATE_AMI: 'Registering launch image from instance snapshot',
    STEP_WAIT_AMI: 'Wait for disk snapshot and launch image to become available',
}


class ImageBuildProgress:
    """Persist observed step states separately from the current activity."""

    __slots__ = ('task', 'steps', 'checklist', 'current', 'background_jobs')

    def __init__(self, task, steps=IMAGE_BUILD_STEP_COUNT, worker_instance_id=''):
        self.task = task
        self.steps = steps
        boot = 'Booting image build worker'
        if worker_instance_id:
            boot += f' ({worker_instance_id})'
        self.checklist = {1: {'step': 1, 'status': 'completed', 'message': boot}}
        self.current = {}
        self.background_jobs = {}

    def publish(self):
        prog = dict(self.current)
        prog['checklist'] = [dict(self.checklist[s]) for s in sorted(self.checklist)]
        write_progress(self.task, prog)
        return prog

    def emit(self, step, phase, percent, message, status='running'):
        self.checklist[step] = {'step': step, 'status': status, 'message': message}
        self.refresh_background_jobs()
        self.current = {
            'phase': phase,
            'percent': percent,
            'message': message,
            'step': step,
            'steps': self.steps,
        }
        return self.publish()

    def complete(self, step, message=None):
        self.checklist[step]['status'] = 'completed'
        if message:
            self.checklist[step]['message'] = message
        self.refresh_background_jobs()
        return self.publish()

    def start_job(self, step, percent, fn, *args):
        thread, result = start_background(fn, *args)
        self.background_jobs[step] = (thread, result)
        self.emit(step, 'DOWNLOADING', percent, IMAGE_BUILD_STEP_NAMES[step])
        return thread, result

    def refresh_background_jobs(self):
        changed = False
        for step, (thread, result) in self.background_jobs.items():
            if self.checklist[step]['status'] == 'running' and not thread.is_alive() and result['error'] is None:
                self.checklist[step]['status'] = 'completed'
                changed = True
        return changed

    def wait(self, jobs, next_action):
        """Wait for parallel jobs, reporting completions and remaining work."""
        pending = list(jobs)
        while pending:
            changed = self.refresh_background_jobs()
            for job in pending[:]:
                step, _, thread, result = job
                if not thread.is_alive():
                    join_background(thread, result)
                    self.checklist[step]['status'] = 'completed'
                    pending.remove(job)
                    changed = True
            labels = [job[1] for job in pending]
            activity = f'Waiting for {" and ".join(labels)} before {next_action}…' if labels else ''
            if self.current.get('activity') != activity:
                self.current.update(message=activity or 'Background work completed', activity=activity)
                changed = True
            if changed:
                self.publish()
            if pending:
                pending[0][2].join(timeout=1)

    def emit_skip(self, step, phase, percent, reason):
        name = IMAGE_BUILD_STEP_NAMES.get(step, f'step {step}')
        reason = (reason or '').strip()
        if reason:
            message = f'{name} - skipped ({reason})'
        else:
            message = f'{name} - skipped'
        return self.emit(step, phase, percent, message, status='skipped')


class heartbeat_loop:
    def __init__(self, phase='BUILDING', message=''):
        self.phase = phase
        self.message = message
        self._stop = threading.Event()

    def __enter__(self):
        self._thread = threading.Thread(target=self._run, daemon=True)
        self._thread.start()
        return self

    def __exit__(self, exc_type, exc, tb):
        self._stop.set()
        self._thread.join(timeout=2)
        write_heartbeat(self.phase, self.message)
        return False

    def _run(self):
        while not self._stop.wait(HEARTBEAT_INTERVAL):
            write_heartbeat(self.phase, self.message)


def instance_id():
    token = subprocess.run(
        ['curl', '-sf', '-X', 'PUT',
         'http://169.254.169.254/latest/api/token',
         '-H', 'X-aws-ec2-metadata-token-ttl-seconds: 60'],
        capture_output=True, text=True, timeout=5
    )
    if token.returncode != 0:
        return ''
    iid = subprocess.run(
        ['curl', '-sf', '-H', f'X-aws-ec2-metadata-token: {token.stdout.strip()}',
         'http://169.254.169.254/latest/meta-data/instance-id'],
        capture_output=True, text=True, timeout=5
    )
    return iid.stdout.strip() if iid.returncode == 0 else ''


def ami_name(project_id, image_id):
    """EC2 registered AMI name: <ProductSlug>/<project_id>/<image_id>. Max 128 chars.

    Keep in sync with defaults.ImageAMIName in internal/defaults/aws_resource_names.go.
    """
    pid = (project_id or '').strip() or 'project'
    iid = (image_id or '').strip() or 'image'
    name = f'{PRODUCT_SLUG}/{pid}/{iid}'
    if len(name) > 128:
        name = name[:128]
    return name


def ami_name_tag(project_id, image_id, bundle_name):
    """EC2 console Name tag; keep in sync with defaults.ImageAMINameTag."""
    return ((bundle_name or '').strip() or ami_name(project_id, image_id))[:256]


def snapshot_name(image_id):
    """Root EBS snapshot Name tag.

    Keep in sync with defaults.ImageRootSnapshotName in internal/defaults/aws_resource_names.go.
    """
    sid = (image_id or '').strip() or 'image'
    return f'lvx-{sid}-snapshot'


def snapshot_ids_for_ami(ami_id, region):
    desc = subprocess.run(
        ['aws', 'ec2', 'describe-images', '--image-ids', ami_id, '--region', region, '--output', 'json'],
        capture_output=True, text=True, timeout=60,
    )
    if desc.returncode != 0:
        raise RuntimeError(desc.stderr or desc.stdout or 'describe-images failed')
    ids = []
    for img in json.loads(desc.stdout).get('Images') or []:
        for bdm in img.get('BlockDeviceMappings') or []:
            ebs = bdm.get('Ebs') or {}
            snap = (ebs.get('SnapshotId') or '').strip()
            if snap:
                ids.append(snap)
    return ids


def tag_image_snapshots(snapshot_ids, project_id, image_id, region, fingerprint=None):
    if not snapshot_ids:
        return
    snap_name = snapshot_name(image_id)
    tag_args = [
        'aws', 'ec2', 'create-tags',
        '--resources', *snapshot_ids,
        '--region', region,
        '--tags',
        f'Key=Name,Value={snap_name}',
        'Key=lvx-deploy:managed,Value=true',
        f'Key=lvx-deploy:project_id,Value={project_id}',
        'Key=lvx-deploy:component,Value=image',
        f'Key=lvx-deploy:image_id,Value={image_id}',
        'Key=lvx-deploy:resource,Value=snapshot',
    ]
    if fingerprint:
        tag_args.append(f'Key=lvx-deploy:fingerprint,Value={fingerprint}')
    subprocess.run(tag_args, capture_output=True, text=True, timeout=30)


def image_create_tags(project_id, image_id, bundle_name, fingerprint):
    """Tag both artifacts atomically when EC2 creates them, before any wait."""
    shared = [
        {'Key': 'lvx-deploy:managed', 'Value': 'true'},
        {'Key': 'lvx-deploy:project_id', 'Value': project_id},
        {'Key': 'lvx-deploy:component', 'Value': 'image'},
        {'Key': 'lvx-deploy:image_id', 'Value': image_id},
    ]
    if fingerprint:
        shared.append({'Key': 'lvx-deploy:fingerprint', 'Value': fingerprint})
    return [
        {'ResourceType': 'image', 'Tags': shared + [
            {'Key': 'Name', 'Value': ami_name_tag(project_id, image_id, bundle_name)},
            {'Key': 'lvx-deploy:lifecycle', 'Value': 'managed'},
        ]},
        {'ResourceType': 'snapshot', 'Tags': shared + [
            {'Key': 'Name', 'Value': snapshot_name(image_id)},
            {'Key': 'lvx-deploy:resource', 'Value': 'snapshot'},
        ]},
    ]


def gpu_flag(instance_type):
    ct = (instance_type or '').lower()
    if ct.startswith('g') or ct.startswith('p'):
        return '--gpus all'
    return ''


def container_start_argv(dest, runtime_type, model_path, port):
    """Return docker argv after the image ref (build-time container command)."""
    runtime_type = (runtime_type or '').strip()
    if runtime_type != 'vllm':
        raise RuntimeError(f'runtime type {runtime_type!r} is not supported for image build')
    explicit = dest.get('container_start_command')
    if isinstance(explicit, list) and explicit:
        return [str(a) for a in explicit]
    model_path = (model_path or '').strip()
    # vllm-openai ENTRYPOINT is already ["vllm", "serve"].
    return [model_path] if model_path else []


def service_container_run_argv(build_run_argv):
    """Return a fresh-container launch command for service-instance boot."""
    argv = list(build_run_argv)
    try:
        restart_idx = argv.index('--restart')
    except ValueError as exc:
        raise RuntimeError('docker run command is missing --restart') from exc
    if restart_idx + 1 >= len(argv):
        raise RuntimeError('docker run command has no --restart value')
    argv[restart_idx + 1] = 'always'
    return argv


def install_service_container_launcher(build_run_argv, path=SERVICE_CONTAINER_LAUNCHER):
    """Persist the exact fresh-container command used by service thin boot."""
    launch_argv = service_container_run_argv(build_run_argv)
    launcher = Path(path)
    launcher.parent.mkdir(parents=True, exist_ok=True)
    launcher.write_text(
        '#!/bin/bash\n'
        'set -euo pipefail\n'
        'exec ' + shlex.join(launch_argv) + '\n',
        encoding='utf-8',
    )
    os.chmod(launcher, 0o755)


def ecr_login(image):
    if '.dkr.ecr.' not in image:
        return
    account = image.split('.')[0]
    pw = subprocess.run(
        ['aws', 'ecr', 'get-login-password', '--region', region],
        capture_output=True, text=True, timeout=30
    )
    if pw.returncode != 0:
        raise RuntimeError(pw.stderr or pw.stdout or 'ecr get-login-password failed')
    login = subprocess.run(
        ['docker', 'login', '--username', 'AWS', '--password-stdin',
         f'{account}.dkr.ecr.{region}.amazonaws.com'],
        input=pw.stdout, capture_output=True, text=True, timeout=30
    )
    if login.returncode != 0:
        raise RuntimeError(login.stderr or login.stdout or 'docker login failed')


# Minimum accepted size for the lvx-auth sidecar binary (~10MiB typical).
LVX_AUTH_MIN_BYTES = 1_000_000


def install_lvx_auth(bucket, region):
    """Download lvx-auth and install a systemd unit (started at service thin-boot)."""
    machine = subprocess.check_output(['uname', '-m'], text=True).strip()
    arch = 'arm64' if machine in ('aarch64', 'arm64') else 'amd64'
    key = lvx_auth_binary_key(arch)
    dest = '/usr/local/bin/lvx-auth'
    cp = subprocess.run(
        ['aws', 's3', 'cp', f's3://{bucket}/{key}', dest, '--region', region],
        capture_output=True, text=True, timeout=120
    )
    if cp.returncode != 0:
        raise RuntimeError(cp.stderr or cp.stdout or f'failed to download lvx-auth from s3://{bucket}/{key}')
    try:
        size = os.path.getsize(dest)
    except OSError as exc:
        raise RuntimeError(f'lvx-auth missing after download at {dest}: {exc}') from exc
    if size < LVX_AUTH_MIN_BYTES:
        raise RuntimeError(
            f'lvx-auth binary too small ({size} bytes) at {dest}; '
            f'expected at least {LVX_AUTH_MIN_BYTES} bytes from s3://{bucket}/{key}'
        )
    # ELF magic - reject empty/corrupt downloads that somehow pass the size floor.
    with open(dest, 'rb') as f:
        magic = f.read(4)
    if magic != b'\x7fELF':
        raise RuntimeError(f'lvx-auth at {dest} is not an ELF binary (got {magic!r})')
    os.chmod(dest, 0o755)
    unit = '''[Unit]
Description=LVX auth reverse proxy
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=-/etc/lvx/auth.env
ExecStart=/usr/local/bin/lvx-auth
ExecReload=/bin/kill -HUP $MAINPID
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
'''
    unit_path = '/etc/systemd/system/lvx-auth.service'
    with open(unit_path, 'w', encoding='utf-8') as f:
        f.write(unit)
    subprocess.run(['systemctl', 'daemon-reload'], capture_output=True, text=True, timeout=30)
    # Enabled at thin-boot after /etc/lvx/auth.env is written; do not start here.


class ContainerStartupError(RuntimeError):
    def __init__(self, message, diagnostics, code, summary, container=None):
        super().__init__(message)
        self.diagnostics = diagnostics
        self.code = code
        self.summary = summary
        self.container = container


def diagnostic_text(value, limit=12000):
    text = str(value)
    if HF_TOKEN:
        text = text.replace(HF_TOKEN, '[REDACTED]')
    text = re.sub(r'\x1b\[[0-?]*[ -/]*[@-~]', '', text)
    text = re.sub(r'[\x00-\x08\x0b-\x1f\x7f]', '', text)
    return text.encode('utf-8')[-limit:].decode('utf-8', errors='ignore').strip()


def container_state():
    try:
        result = subprocess.run(
            ['docker', 'inspect', '--format', '{{json .State}}', 'lvx-srv'],
            capture_output=True, text=True, errors='replace', timeout=10,
        )
        if result.returncode != 0:
            return {}, diagnostic_text(result.stderr or result.stdout, 500)
        return json.loads(result.stdout), ''
    except Exception as exc:
        return {}, diagnostic_text(exc, 500)


def container_logs(errors, since=None):
    cmd = ['docker', 'logs', '--timestamps', '--tail', str(CONTAINER_SCAN_LINES)]
    if since is not None:
        cmd += ['--since', str(since)]
    try:
        result = subprocess.run(
            cmd + ['lvx-srv'], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
            text=True, errors='replace', timeout=10,
        )
        if result.returncode != 0:
            return '', diagnostic_text(result.stdout)
        # Scan before applying the CloudWatch line and byte limits. Keep the
        # first exception across polls and the two most recent distinct ones.
        lines = result.stdout.splitlines()
        for line in lines:
            if re.search(r'\b\w*(?:Error|Exception):', line):
                error = diagnostic_text(line, 500)
                if error and error not in errors:
                    errors.append(error)
                    if len(errors) > 3:
                        del errors[1]
        return diagnostic_text('\n'.join(lines[-CONTAINER_LOG_LINES:])), ''
    except Exception as exc:
        return '', diagnostic_text(exc, 500)


def startup_failure(message, state, state_error, last_probe, errors):
    diagnostics = []
    code = 'image_build.container_startup_failed'
    summary = 'Inference container stopped before becoming healthy'
    container = None
    if state:
        container = {
            'status': state.get('Status', 'unknown'),
            'exit_code': state.get('ExitCode'),
            'oom_killed': bool(state.get('OOMKilled')),
        }
        diagnostics.append(
            f'Container: {state.get("Status", "unknown")}; '
            f'exit code: {state.get("ExitCode", "unknown")}; '
            f'OOM killed: {str(bool(state.get("OOMKilled"))).lower()}'
        )
        if state.get('Error'):
            diagnostics.append('Docker error: ' + diagnostic_text(state['Error'], 1000))
    elif state_error:
        diagnostics.append('Container state unavailable: ' + state_error)
    if last_probe:
        diagnostics.append('Last health check: ' + diagnostic_text(last_probe, 1000))
    logs, log_error = container_logs(errors)
    if logs:
        cw_log('container.logs', output=logs, final=True)
    if errors or logs:
        recent = [diagnostic_text(line, 500) for line in logs.splitlines()[-20:]]
        diagnostics.append('Container startup errors and recent logs:')
        diagnostics.extend(error for error in errors if error not in recent)
        diagnostics.extend(recent)
    if not logs:
        diagnostics.append(
            'Container logs unavailable: ' + log_error if log_error else 'Container produced no startup logs.'
        )
    if container and container['oom_killed']:
        code = 'image_build.container_oom'
        summary = 'Inference container was OOM-killed'
        if container['exit_code'] is not None:
            summary += f' (exit code {container["exit_code"]})'
    elif container and container['status'] in ('exited', 'dead'):
        code = 'image_build.container_exited'
        if container['exit_code'] is None:
            summary = f'Inference container {container["status"]}'
        else:
            summary = f'Inference container exited with code {container["exit_code"]} (OOM-killed: no)'
    elif message.startswith('health check timed out'):
        code = 'image_build.health_timeout'
        summary = 'Inference container did not become healthy before the timeout'
    cw_log('health.wait.failed', level='error', message=message, diagnostics=diagnostics)
    raise ContainerStartupError(message, diagnostics, code, summary, container)


def wait_for_health(port, path):
    url = f'http://127.0.0.1:{port}{path or "/health"}'
    deadline = time.time() + HEALTH_MAX_WAIT
    next_log = 0
    log_since = None
    errors = []
    last_probe = ''
    while time.time() < deadline:
        state, state_error = container_state()
        if state.get('Status') in ('exited', 'dead') or state.get('OOMKilled'):
            startup_failure('inference container stopped before becoming healthy', state, state_error, last_probe, errors)
        try:
            with urllib.request.urlopen(url, timeout=5) as resp:
                if 200 <= resp.status < 300:
                    return
                last_probe = f'HTTP {resp.status}'
        except urllib.error.HTTPError as exc:
            last_probe = diagnostic_text(exc, 500)
            try:
                with exc:
                    body = diagnostic_text(exc.read(512).decode('utf-8', errors='replace'), 500)
                if body:
                    last_probe += ': ' + body
            except Exception:
                pass
        except Exception as exc:
            last_probe = diagnostic_text(exc, 1000)
        if time.time() >= next_log:
            # Start the next read here to include logs written during this read.
            cursor = int(time.time())
            logs, log_error = container_logs(errors, log_since)
            if logs:
                cw_log('container.logs', output=logs)
            if log_error:
                cw_log('container.logs.unavailable', level='warn', message=log_error)
            cw_log('health.wait.progress', last_probe=last_probe,
                   container_status=state.get('Status', 'unknown'), state_error=state_error)
            log_since = cursor
            next_log = time.time() + CONTAINER_LOG_INTERVAL
        time.sleep(HEALTH_POLL_INTERVAL)
    state, state_error = container_state()
    startup_failure(f'health check timed out at {url}', state, state_error, last_probe, errors)


def wait_for_ami(ami_id):
    deadline = time.time() + AMI_MAX_WAIT
    while time.time() < deadline:
        out = subprocess.run(
            ['aws', 'ec2', 'describe-images',
             '--image-ids', ami_id,
             '--region', region,
             '--output', 'json'],
            capture_output=True, text=True, timeout=30
        )
        if out.returncode == 0:
            data = json.loads(out.stdout)
            images = data.get('Images') or []
            if images and images[0].get('State') == 'available':
                return
        time.sleep(AMI_POLL_INTERVAL)
    raise RuntimeError(f'Launch image {ami_id} did not become available in time')


def record_created_ami(task, dest, ami_id):
    """Retain the registered image identity before the availability wait."""
    dest['pending_ami_id'] = ami_id
    task.setdefault('destination', {})['ami'] = dest
    task['updated_at'] = now()
    if not write_task(task):
        raise RuntimeError(f'Could not persist registered launch image {ami_id}; use project audit or purge to locate it')


def fail_task(task, message):
    msg = str(message).strip()
    summary = getattr(message, 'summary', '')
    if not summary:
        summary = msg.splitlines()[0] if msg else 'Image build failed'
        summary = summary.removesuffix(' No launch image was created.')
        summary = summary.removesuffix(' No AMI was created.')
        summary = diagnostic_text(summary, 240)
    ami = (task.get('destination') or {}).get('ami') or {}
    if msg and not (ami.get('ami_id') or ami.get('pending_ami_id')) and 'no launch image was created' not in msg.lower() and 'no ami was created' not in msg.lower():
        msg += ' No launch image was created.'
    task['status'] = 'FAILED'
    task['phase'] = 'COMPLETED'
    task['error'] = {
        'code': str(getattr(message, 'code', 'image_build.failed')),
        'summary': summary,
        'message': msg,
        'retryable': True,
    }
    container = getattr(message, 'container', None)
    if container:
        task['error']['container'] = container
    diagnostics = getattr(message, 'diagnostics', None)
    if diagnostics:
        task['error']['diagnostics'] = diagnostics
    task['updated_at'] = now()
    cw_log('build.failed', level='error', message=msg)


def hf_headers():
    headers = {'User-Agent': 'lvx-image-build-worker/1.0'}
    if HF_TOKEN:
        headers['Authorization'] = 'Bearer ' + HF_TOKEN
    return headers


def list_hf_files(repo_id, revision):
    files = []
    revision = urllib.parse.quote(revision, safe='')
    url = HF_BASE + '/api/models/' + repo_id + '/tree/' + revision + '?recursive=true'
    while url:
        req = urllib.request.Request(url, headers=hf_headers())
        with urllib.request.urlopen(req) as resp:
            items = json.loads(resp.read())
            link = resp.headers.get('Link', '')
        for item in items:
            if item.get('type') == 'file' and not any(item['path'].endswith(ext) for ext in IGNORE_EXTS):
                files.append(item['path'])
        url = None
        for part in link.split(','):
            if 'rel="next"' in part:
                url = part.strip().split('>')[0].lstrip('<')
    return files


def download_hf_file(repo_id, revision, file_path):
    revision = urllib.parse.quote(revision, safe='')
    encoded_path = urllib.parse.quote(file_path, safe='/')
    url = HF_BASE + '/' + repo_id + '/resolve/' + revision + '/' + encoded_path + '?download=true'
    dest = Path(LOCAL_MODEL_DIR) / file_path
    dest.parent.mkdir(parents=True, exist_ok=True)
    req = urllib.request.Request(url, headers=hf_headers())
    with urllib.request.urlopen(req) as resp, open(dest, 'wb') as out:
        while True:
            chunk = resp.read(8 * 1024 * 1024)
            if not chunk:
                break
            out.write(chunk)


def download_hf_model(repo_id, revision, max_workers=HF_DOWNLOAD_WORKERS):
    cw_log('model.download.start', repo_id=repo_id, revision=revision, workers=max_workers)
    files = list_hf_files(repo_id, revision)
    total = len(files)
    if total == 0:
        raise RuntimeError(f'no model files found in Hugging Face repo {repo_id}@{revision}')

    progress_lock = threading.Lock()
    completed = 0

    def download_one(file_path):
        nonlocal completed
        download_hf_file(repo_id, revision, file_path)
        with progress_lock:
            completed += 1
            if completed == 1 or completed == total or completed % 10 == 0:
                cw_log('model.download.progress', repo_id=repo_id, index=completed, total=total, file=file_path)

    with ThreadPoolExecutor(max_workers=max_workers) as executor:
        futures = [executor.submit(download_one, file_path) for file_path in files]
        for future in as_completed(futures):
            future.result()

    cw_log('model.download.done', repo_id=repo_id, file_count=total)


def model_s3_prefix(dest, model_id):
    prefix = (dest.get('model_s3_prefix') or '').strip('/')
    if not prefix and model_id:
        prefix = f'models/{model_id}'
    return prefix


def start_background(fn, *args, **kwargs):
    result = {'error': None, 'value': None}

    def runner():
        try:
            result['value'] = fn(*args, **kwargs)
        except Exception as exc:
            result['error'] = exc

    thread = threading.Thread(target=runner, daemon=True)
    thread.start()
    return thread, result


def join_background(thread, result):
    thread.join()
    if result['error'] is not None:
        raise result['error']
    return result['value']


def pull_runtime_image(image):
    cw_log('docker.pull.start', image=image)
    ecr_login(image)
    pull = subprocess.run(['docker', 'pull', image], capture_output=True, text=True, timeout=1800)
    if pull.returncode != 0:
        raise RuntimeError(pull.stderr or pull.stdout or 'docker pull failed')
    cw_log('docker.pull.done', image=image)


def sync_model_from_s3(prefix):
    cw_log('model.sync.start', prefix=prefix)
    subprocess.run(['mkdir', '-p', MODEL_INSTALL_DIR], check=True)
    sync = subprocess.run(
        ['aws', 's3', 'sync', f's3://{bucket}/{prefix}/', MODEL_INSTALL_DIR + '/'],
        capture_output=True, text=True, timeout=3600,
    )
    if sync.returncode != 0:
        raise RuntimeError(sync.stderr or sync.stdout or 's3 sync failed')
    cw_log('model.sync.done', prefix=prefix)


def install_model_from_local(source_dir=LOCAL_MODEL_DIR, dest_dir=MODEL_INSTALL_DIR):
    cw_log('model.install.local.start', source=source_dir, dest=dest_dir)
    shutil.rmtree(dest_dir, ignore_errors=True)
    os.makedirs(dest_dir, exist_ok=True)
    rsync = subprocess.run(
        ['rsync', '-a', source_dir + '/', dest_dir + '/'],
        capture_output=True, text=True, timeout=3600,
    )
    if rsync.returncode == 0:
        cw_log('model.install.local.done', dest=dest_dir)
        return
    shutil.copytree(source_dir, dest_dir, dirs_exist_ok=True)
    cw_log('model.install.local.done', dest=dest_dir, method='copytree')


def upload_model_to_s3(prefix, model_id, source_dir=LOCAL_MODEL_DIR):
    cw_log('model.upload.start', prefix=prefix)
    sync = subprocess.run(
        ['aws', 's3', 'sync', source_dir + '/', f's3://{bucket}/{prefix}/', '--region', region],
        capture_output=True, text=True, timeout=7200,
    )
    if sync.returncode != 0:
        raise RuntimeError(sync.stderr or sync.stdout or 'model upload to s3 failed')
    write_manifest(model_id, source_dir=source_dir)
    cw_log('model.upload.done', prefix=prefix)


def acquire_hf_model_local(dest, task, model_id, progress):
    """Download Hugging Face model locally and begin background S3 persistence."""
    model_source = dest.get('model_source') or {}
    hf = model_source.get('hugging_face') or {}
    repo_id = hf.get('repo_id')
    revision = hf.get('revision') or 'main'
    if not repo_id:
        raise RuntimeError('hugging_face model acquisition requested but model_source is missing repo_id')

    prefix = model_s3_prefix(dest, model_id)
    progress.emit(STEP_HF_DOWNLOAD, 'DOWNLOADING', 12, IMAGE_BUILD_STEP_NAMES[STEP_HF_DOWNLOAD])
    shutil.rmtree(LOCAL_MODEL_DIR, ignore_errors=True)
    os.makedirs(LOCAL_MODEL_DIR, exist_ok=True)
    download_hf_model(repo_id, revision)
    progress.complete(STEP_HF_DOWNLOAD)

    progress.emit_skip(
        STEP_SYNC_MODEL,
        'DOWNLOADING',
        14,
        'loaded from Hugging Face download',
    )
    progress.emit(STEP_HF_INSTALL, 'DOWNLOADING', 16, IMAGE_BUILD_STEP_NAMES[STEP_HF_INSTALL])
    install_model_from_local()
    progress.complete(STEP_HF_INSTALL)
    return prefix


def manifest_exists(model_id):
    key = model_manifest_key(model_id)
    result = subprocess.run(
        ['aws', 's3api', 'head-object', '--bucket', bucket, '--key', key, '--region', region],
        capture_output=True, text=True,
    )
    return result.returncode == 0


def write_manifest(model_id, source_dir=LOCAL_MODEL_DIR):
    files = []
    for root, _, names in os.walk(source_dir):
        for name in names:
            rel = os.path.relpath(os.path.join(root, name), source_dir)
            files.append(rel)
    manifest = {
        'version': 1,
        'model_id': model_id,
        'file_count': len(files),
        'files': sorted(files),
        'staged_at': now(),
    }
    manifest_key = model_manifest_key(model_id)
    with open('/tmp/manifest.json', 'w', encoding='utf-8') as handle:
        json.dump(manifest, handle)
    subprocess.run(
        ['aws', 's3api', 'put-object',
         '--bucket', bucket,
         '--key', manifest_key,
         '--body', '/tmp/manifest.json',
         '--region', region,
         '--content-type', 'application/json'],
        check=True,
    )
    cw_log('model.manifest.write', key=manifest_key, model_id=model_id)


def build_task(task, iid):
    dest = (task.get('destination') or {}).get('ami') or {}
    image = dest.get('cached_image_uri') or ''
    port = int(dest.get('container_port') or 8000)
    health_path = dest.get('container_health_path') or '/health'
    instance_type = dest.get('instance_type') or ''
    fingerprint = dest.get('fingerprint') or ''
    sid = task.get('image_id') or image_id
    runtime_type = (dest.get('runtime_type') or '').strip() or 'vllm'
    model_id = (dest.get('staging_model_id') or task.get('model_id') or '').strip()
    acquisition = (dest.get('model_acquisition') or 's3_cached').strip()

    if not image:
        raise RuntimeError('task missing cached_image_uri')

    prefix = model_s3_prefix(dest, model_id)
    if not prefix:
        raise RuntimeError('task missing model_s3_prefix')

    progress = ImageBuildProgress(task, worker_instance_id=iid)

    pull_thread, pull_result = progress.start_job(STEP_RUNTIME, 8, pull_runtime_image, image)
    model_sync_thread = None
    model_sync_result = None
    s3_upload_thread = None
    s3_upload_result = None
    model_local_ready = False
    stage_upload_step_set = False

    try:
        if acquisition == 'hugging_face' and not manifest_exists(model_id):
            prefix = acquire_hf_model_local(dest, task, model_id, progress)
            model_local_ready = True
            s3_upload_thread, s3_upload_result = progress.start_job(
                STEP_STAGE_UPLOAD, 24, upload_model_to_s3, prefix, model_id,
            )
            stage_upload_step_set = True
        elif manifest_exists(model_id):
            cw_log('model.cache.hit', model_id=model_id, prefix=prefix)
            progress.emit_skip(
                STEP_HF_DOWNLOAD,
                'DOWNLOADING',
                12,
                'already in project storage',
            )
            model_sync_thread, model_sync_result = progress.start_job(STEP_SYNC_MODEL, 16, sync_model_from_s3, prefix)
            progress.emit_skip(
                STEP_HF_INSTALL,
                'DOWNLOADING',
                20,
                'handled by project storage copy',
            )
            progress.emit_skip(
                STEP_STAGE_UPLOAD,
                'DOWNLOADING',
                24,
                'already staged',
            )
            stage_upload_step_set = True
        else:
            progress.emit_skip(
                STEP_HF_DOWNLOAD,
                'DOWNLOADING',
                12,
                'already in project storage',
            )
            model_sync_thread, model_sync_result = progress.start_job(STEP_SYNC_MODEL, 16, sync_model_from_s3, prefix)
            progress.emit_skip(
                STEP_HF_INSTALL,
                'DOWNLOADING',
                20,
                'handled by project storage copy',
            )
            progress.emit_skip(
                STEP_STAGE_UPLOAD,
                'DOWNLOADING',
                24,
                'already in project storage',
            )
            stage_upload_step_set = True

        jobs = [(STEP_RUNTIME, 'runtime image pull', pull_thread, pull_result)]
        if model_sync_thread is not None:
            jobs.append((STEP_SYNC_MODEL, 'staged model copy', model_sync_thread, model_sync_result))
        elif not model_local_ready:
            raise RuntimeError('model artifacts are not available locally or in project storage')
        progress.wait(jobs, 'starting the inference container')
        pull_thread = None
    except Exception:
        if pull_thread is not None:
            pull_thread.join()
        if s3_upload_thread is not None:
            s3_upload_thread.join()
        raise

    # The build command uses the worker's model path.
    container_argv = container_start_argv(dest, runtime_type, MODEL_INSTALL_DIR, port)
    gpu = gpu_flag(instance_type)

    progress.emit(STEP_START_CONTAINER, 'WARMING', 55, IMAGE_BUILD_STEP_NAMES[STEP_START_CONTAINER])
    cw_log('container.start', container_argv=container_argv)

    subprocess.run(['docker', 'rm', '-f', 'lvx-srv'], capture_output=True)
    run_cmd = [
        'docker', 'run', '-d',
        '--name', 'lvx-srv',
        # Service boot enables restart after the GPU is ready.
        '--restart', 'no',
        # The ALB reaches inference through lvx-auth.
        '-p', f'127.0.0.1:{port}:{port}',
        '-v', f'{MODEL_INSTALL_DIR}:{MODEL_INSTALL_DIR}:ro',
        '-e', f'AWS_DEFAULT_REGION={region}',
    ]
    if gpu:
        run_cmd.extend(gpu.split())
    container_run_argv = run_cmd + [image] + container_argv
    # Allow for slow container creation during background model upload.
    run = subprocess.run(
        container_run_argv,
        capture_output=True, text=True, timeout=600,
    )
    if run.returncode != 0:
        raise RuntimeError(run.stderr or run.stdout or 'docker run failed')
    progress.complete(STEP_START_CONTAINER)

    progress.emit(STEP_HEALTH, 'VERIFYING', 70, IMAGE_BUILD_STEP_NAMES[STEP_HEALTH])
    cw_log('health.wait.start', port=port, path=health_path)
    wait_for_health(port, health_path)
    progress.complete(STEP_HEALTH)
    cw_log('health.wait.done', port=port, path=health_path)

    # A baked torch compile cache can break EngineCore on service boot.
    progress.emit(STEP_PREP_AMI, 'UPLOADING', 82, IMAGE_BUILD_STEP_NAMES[STEP_PREP_AMI])
    clear = subprocess.run(
        ['docker', 'exec', 'lvx-srv', 'rm', '-rf', '/root/.cache/vllm'],
        capture_output=True, text=True, timeout=60
    )
    if clear.returncode != 0:
        cw_log('container.cache.clear.failed', stderr=(clear.stderr or clear.stdout or '')[:500])
    else:
        cw_log('container.cache.cleared')
    stop = subprocess.run(
        ['docker', 'stop', 'lvx-srv'],
        capture_output=True, text=True, timeout=120
    )
    if stop.returncode != 0:
        raise RuntimeError(stop.stderr or stop.stdout or 'docker stop lvx-srv failed')
    cw_log('container.stopped_for_ami')
    progress.complete(STEP_PREP_AMI)

    if s3_upload_thread is not None:
        progress.wait(
            [(STEP_STAGE_UPLOAD, 'model upload to project storage', s3_upload_thread, s3_upload_result)],
            'baking the launch image',
        )
    elif not stage_upload_step_set:
        progress.emit_skip(
            STEP_STAGE_UPLOAD,
            'UPLOADING',
            83,
            'already staged',
        )

    progress.emit(STEP_LVX_AUTH, 'UPLOADING', 84, IMAGE_BUILD_STEP_NAMES[STEP_LVX_AUTH])
    install_lvx_auth(bucket, region)
    cw_log('lvx_auth.installed', size=os.path.getsize('/usr/local/bin/lvx-auth'))

    # Save argv so service boot can recreate the container with fresh NVIDIA state.
    install_service_container_launcher(container_run_argv)
    cw_log('container.launcher.installed', path=SERVICE_CONTAINER_LAUNCHER)
    progress.complete(STEP_LVX_AUTH)

    # Flush lvx-auth to disk before the no-reboot snapshot.
    subprocess.run(['sync'], check=False, timeout=60)
    time.sleep(2)
    subprocess.run(['sync'], check=False, timeout=60)

    progress.emit(STEP_CREATE_AMI, 'UPLOADING', 84, IMAGE_BUILD_STEP_NAMES[STEP_CREATE_AMI])
    cw_log('ami.create.start', instance_id=iid)

    name = ami_name(project_id, sid)
    create = subprocess.run(
        ['aws', 'ec2', 'create-image',
         '--instance-id', iid,
         '--name', name,
         '--description', f'LVX image build for {sid}',
         '--no-reboot',
         '--tag-specifications', json.dumps(image_create_tags(project_id, sid, dest.get('bundle_name'), fingerprint)),
         '--region', region,
         '--output', 'json'],
        capture_output=True, text=True, timeout=60
    )
    if create.returncode != 0:
        raise RuntimeError(create.stderr or create.stdout or 'create-image failed')
    ami_id = json.loads(create.stdout).get('ImageId')
    if not ami_id:
        raise RuntimeError('create-image returned no ImageId')
    # Record the pending AMI so teardown can find it if the worker stops.
    record_created_ami(task, dest, ami_id)
    cw_log('ami.create.submitted', ami_id=ami_id, ami_name=name)

    tag_args = [
        'aws', 'ec2', 'create-tags',
        '--resources', ami_id,
        '--region', region,
        '--tags',
        f'Key=Name,Value={ami_name_tag(project_id, sid, dest.get("bundle_name"))}',
        'Key=lvx-deploy:managed,Value=true',
        f'Key=lvx-deploy:project_id,Value={project_id}',
        'Key=lvx-deploy:component,Value=image',
        f'Key=lvx-deploy:image_id,Value={sid}',
        'Key=lvx-deploy:lifecycle,Value=managed',
    ]
    if fingerprint:
        tag_args.append(f'Key=lvx-deploy:fingerprint,Value={fingerprint}')
    subprocess.run(tag_args, capture_output=True, text=True, timeout=30)

    progress.emit(STEP_CREATE_AMI, 'UPLOADING', 85, f'Launch image registered ({ami_id})')
    progress.complete(STEP_CREATE_AMI)
    progress.emit(
        STEP_WAIT_AMI,
        'UPLOADING',
        92,
        'Waiting for disk snapshot and launch image to become available (may take 30+ minutes)',
    )
    wait_for_ami(ami_id)
    progress.complete(STEP_WAIT_AMI)
    cw_log('ami.create.done', ami_id=ami_id)

    root_snapshot_ids = snapshot_ids_for_ami(ami_id, region)
    tag_image_snapshots(root_snapshot_ids, project_id, sid, region, fingerprint=fingerprint)
    cw_log('ami.snapshots.tagged', snapshot_ids=root_snapshot_ids)

    dest['ami_id'] = ami_id
    dest.pop('pending_ami_id', None)
    if root_snapshot_ids:
        dest['root_snapshot_ids'] = root_snapshot_ids
    dest['built_at'] = now()
    dest['launch_command'] = 'docker start lvx-srv'
    if not dest.get('listen_port'):
        dest['listen_port'] = 8080
    task.setdefault('destination', {})['ami'] = dest
    task['status'] = 'SUCCEEDED'
    task['phase'] = 'COMPLETED'
    task['progress'] = {
        'phase': 'COMPLETED',
        'percent': 100,
        'message': f'built {ami_id}',
        'step': STEP_WAIT_AMI,
        'steps': IMAGE_BUILD_STEP_COUNT,
        'checklist': [dict(progress.checklist[s]) for s in sorted(progress.checklist)],
        'updated_at': now(),
    }
    task['completed_at'] = now()
    task['updated_at'] = now()
    task['error'] = None

    write_progress(task, task['progress'])
    cw_log('build.succeeded', ami_id=ami_id, image_id=sid)
    return task


def configure_task_logging(task):
    # Go reserves the attempt before launch. Honor its stream even when the
    # task is already RUNNING; do not allocate another attempt in the worker.
    stream_name = task.get('log_stream_name')
    if stream_name:
        set_log_stream(stream_name)
        ensure_log_stream(stream_name)


def main():
    started_at = time.time()
    consecutive_read_failures = 0

    iid = instance_id()
    if not iid:
        cw_log('worker.error', level='error', message='failed to resolve instance id')
        print('failed to resolve instance id', file=sys.stderr)
        sys.exit(1)

    cw_log('python.start', instance_id=iid)
    write_heartbeat('BUILDING', 'loading build task')

    task = None
    for _ in range(TASK_READ_TIMEOUT // 5):
        if time.time() - started_at > WORKER_TIMEOUT:
            cw_log('worker.timeout', level='error', message='worker timed out before task load')
            sys.exit(1)
        task = read_task()
        if task is not None:
            break
        consecutive_read_failures += 1
        cw_log('task.read.failed', level='warn', attempt=consecutive_read_failures)
        time.sleep(5)

    if task is None:
        cw_log('task.read.timeout', level='error', message='could not read build task from S3')
        sys.exit(1)

    sid = task.get('image_id') or image_id
    task_id = task.get('id') or ''
    configure_task_logging(task)
    write_heartbeat('BUILDING', f'building {sid}')
    cw_log('task.claimed', image_id=sid, task_id=task_id, attempt=task.get('attempt'))

    with heartbeat_loop('BUILDING', f'building {sid}'):
        try:
            build_task(task, iid)
        except Exception as exc:
            fail_task(task, exc)
            failed_progress = dict(task.get('progress') or {})
            failed_progress.update({
                'phase': 'COMPLETED',
                'message': str(exc),
            })
            failed_progress.pop('activity', None)
            write_progress(task, failed_progress)

    write_task(task)
    if task.get('status') == 'FAILED':
        sys.exit(1)


if __name__ == '__main__':
    main()
