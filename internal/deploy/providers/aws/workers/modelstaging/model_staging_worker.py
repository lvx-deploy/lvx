import json, os, sys, time, subprocess, urllib.parse, urllib.request, threading
from pathlib import Path

# Mirrors internal/defaults/defaults.go (ProductSlug, AWSControlPrefix, S3 keys).
PRODUCT_SLUG = 'lvx-deploy'
CONTROL_PATH_PREFIX = f'.{PRODUCT_SLUG}'
CONTROL_PREFIX = f'{CONTROL_PATH_PREFIX}/'


def model_worker_heartbeat_key(worker_id):
    return f'{CONTROL_PREFIX}workers/model-staging/{worker_id}.json'


def model_staging_progress_key(model_id):
    return f'{CONTROL_PREFIX}tasks/model/{model_id}/progress.json'


def model_manifest_key(model_id):
    return f'models/{model_id}/{CONTROL_PATH_PREFIX}/manifest.json'


BUCKET      = os.environ["LVX_STAGING_BUCKET"]
QUEUE_KEY   = os.environ["LVX_QUEUE_KEY"]
REGION      = os.environ["LVX_REGION"]
HF_TOKEN    = os.environ.get("HUGGING_FACE_TOKEN") or ""
WORKER_ID   = os.environ.get("LVX_WORKER_ID") or ""
# Use /var/tmp (root EBS), not /tmp - AL2023 mounts /tmp as tmpfs (RAM-sized).
LOCAL_DIR   = "/var/tmp/lvx-model"
HF_BASE     = "https://huggingface.co"
IGNORE_EXTS = (".msgpack", ".h5")
log_group   = os.environ.get('LVX_LOG_GROUP', '')
log_stream  = os.environ.get('LVX_LOG_STREAM', '')

HEARTBEAT_INTERVAL = 30  # seconds
PROGRESS_INTERVAL  = 30  # seconds

_elapsed_t0 = time.time()
_phase_t0 = None

_CLAIM_EVENTS = frozenset({'task.claim', 'task.claimed'})
_COMPLETE_SUFFIXES = ('.done', '.complete', '.failed', '.succeeded')
_TERMINAL_EVENTS = frozenset({
    'task.succeeded', 'task.failed', 'task.skip_ready',
    'build.succeeded', 'build.failed',
})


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


def mark_phase_start():
    global _phase_t0
    _phase_t0 = time.time()


def task_log_stream(asset_id, attempt):
    if not asset_id or attempt < 1:
        return ''
    return f'{asset_id}-{attempt:03d}'


def set_log_stream(name):
    global log_stream
    log_stream = name


def ensure_log_stream(name):
    if not log_group or not name:
        return
    subprocess.run(
        ['aws', 'logs', 'create-log-stream',
         '--log-group-name', log_group,
         '--log-stream-name', name,
         '--region', REGION],
        check=False, capture_output=True, timeout=10
    )


def cw_log(event, level='info', **kwargs):
    if not log_group or not log_stream:
        return
    payload = {'level': level, 'event': event}
    payload.update(_timing_fields(event, kwargs))
    payload.update(kwargs)
    msg = json.dumps(payload)
    try:
        subprocess.run(
            ['aws', 'logs', 'put-log-events',
            '--log-group-name', log_group,
            '--log-stream-name', log_stream,
            '--log-events', json.dumps([{'timestamp': int(time.time() * 1000), 'message': msg}]),
            '--region', REGION],
            check=False, capture_output=True, timeout=10
        )
    except Exception:
        pass


def read_queue():
    r = subprocess.run(
        ["aws", "s3api", "get-object",
        "--bucket", BUCKET, "--key", QUEUE_KEY,
        "--region", REGION, "/tmp/queue.json",
        "--output", "json"],
        capture_output=True, text=True, check=True)
    meta = json.loads(r.stdout)
    with open("/tmp/queue.json") as f:
        q = json.load(f)
    return q, meta.get("ETag", "")


def write_queue(q, etag):
    with open("/tmp/queue.json", "w") as f:
        json.dump(q, f)
    cmd = ["aws", "s3api", "put-object",
            "--bucket", BUCKET, "--key", QUEUE_KEY,
            "--body", "/tmp/queue.json",
            "--region", REGION,
            "--content-type", "application/json"]
    if etag:
        cmd += ["--if-match", etag]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        if "PreconditionFailed" in r.stderr:
            return False
        raise Exception("write_queue failed: " + r.stderr)
    return True


def now_utc():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def put_s3_json(key, body):
    """Best-effort S3 JSON write; never raises."""
    try:
        with open("/tmp/lvx-staging-payload.json", "w") as f:
            f.write(body)
        subprocess.run(
            ["aws", "s3api", "put-object",
            "--bucket", BUCKET,
            "--key", key,
            "--body", "/tmp/lvx-staging-payload.json",
            "--region", REGION,
            "--content-type", "application/json"],
            check=False, capture_output=True, timeout=30)
    except Exception:
        pass


def write_heartbeat():
    if not WORKER_ID:
        return
    key = model_worker_heartbeat_key(WORKER_ID)
    body = json.dumps({"worker_id": WORKER_ID, "updated_at": now_utc()})
    put_s3_json(key, body)


def delete_heartbeat():
    if not WORKER_ID:
        return
    key = model_worker_heartbeat_key(WORKER_ID)
    try:
        subprocess.run(
            ["aws", "s3api", "delete-object",
            "--bucket", BUCKET, "--key", key, "--region", REGION],
            check=False, capture_output=True, timeout=30)
    except Exception:
        pass


def write_progress(model_id, phase, percent, downloaded=0, total=0, message=""):
    key = model_staging_progress_key(model_id)
    payload = {
        "phase": phase,
        "percent": percent,
        "total": {"files": total},
        "downloaded": {"files": downloaded},
        "updated_at": now_utc(),
    }
    if message:
        payload["message"] = message
    put_s3_json(key, json.dumps(payload))


class progress_reporter:
    """Writes progress.json and worker heartbeat on a fixed interval."""

    def __init__(self, model_id):
        self.model_id = model_id
        self.phase = "DOWNLOADING"
        self.percent = 0
        self.downloaded = 0
        self.total = 0
        self.message = ""
        self._stop = threading.Event()
        self._thread = None

    def start(self):
        write_progress(self.model_id, self.phase, self.percent,
                       downloaded=self.downloaded, total=self.total, message=self.message)
        write_heartbeat()
        self._thread = threading.Thread(target=self._loop, daemon=True)
        self._thread.start()

    def stop(self):
        self._stop.set()
        if self._thread:
            self._thread.join(timeout=2)
        write_progress(self.model_id, self.phase, self.percent,
                       downloaded=self.downloaded, total=self.total, message=self.message)
        write_heartbeat()

    def update(self, phase=None, percent=None, downloaded=None, total=None, message=None):
        if phase is not None:
            self.phase = phase
        if percent is not None:
            self.percent = percent
        if downloaded is not None:
            self.downloaded = downloaded
        if total is not None:
            self.total = total
        if message is not None:
            self.message = message

    def _loop(self):
        while not self._stop.wait(PROGRESS_INTERVAL):
            write_progress(self.model_id, self.phase, self.percent,
                           downloaded=self.downloaded, total=self.total, message=self.message)
            write_heartbeat()


def claim_task(task_id, model_id):
    for _ in range(5):
        q, etag = read_queue()
        n = now_utc()
        claimed = False
        stream_name = ''
        for t in q["tasks"]:
            if t["id"] == task_id and t["status"] == "QUEUED":
                attempt = int(t.get("attempt") or 0) + 1
                stream_name = task_log_stream(model_id, attempt)
                t["attempt"] = attempt
                t["status"] = "RUNNING"
                t["started_at"] = n
                t["updated_at"] = n
                t["log_stream_name"] = stream_name
                claimed = True
                break
        if not claimed:
            return False
        q["updated_at"] = n
        if write_queue(q, etag):
            if stream_name:
                set_log_stream(stream_name)
                ensure_log_stream(stream_name)
            return True
        time.sleep(2)
    return False


def finish_task(task_id, success, error_msg=""):
    for _ in range(5):
        q, etag = read_queue()
        n = now_utc()
        for t in q["tasks"]:
            if t["id"] == task_id:
                t["status"] = "SUCCEEDED" if success else "FAILED"
                t["completed_at"] = n
                t["updated_at"] = n
                if success:
                    t.pop("error", None)
                elif error_msg:
                    t["error"] = {"message": error_msg}
        q["updated_at"] = n
        if write_queue(q, etag):
            return True
        time.sleep(2)
    return False


def hf_headers():
    h = {"User-Agent": "lvx-staging-worker/1.0"}
    if HF_TOKEN:
        h["Authorization"] = "Bearer " + HF_TOKEN
    return h


def list_hf_files(repo_id, revision):
    files = []
    revision = urllib.parse.quote(revision, safe="")
    url = HF_BASE + "/api/models/" + repo_id + "/tree/" + revision + "?recursive=true"
    while url:
        req = urllib.request.Request(url, headers=hf_headers())
        with urllib.request.urlopen(req) as r:
            items = json.loads(r.read())
            link  = r.headers.get("Link", "")
        for item in items:
            if item.get("type") == "file" and \
               not any(item["path"].endswith(s) for s in IGNORE_EXTS):
                files.append(item["path"])
        url = None
        for part in link.split(","):
            if 'rel="next"' in part:
                url = part.strip().split(">")[0].lstrip("<")
    return files


def download_hf_file(repo_id, revision, file_path, reporter=None):
    revision = urllib.parse.quote(revision, safe="")
    encoded_path = urllib.parse.quote(file_path, safe="/")
    url  = HF_BASE + "/" + repo_id + "/resolve/" + revision + "/" + encoded_path + "?download=true"
    dest = Path(LOCAL_DIR) / file_path
    dest.parent.mkdir(parents=True, exist_ok=True)
    req  = urllib.request.Request(url, headers=hf_headers())
    with urllib.request.urlopen(req) as r, open(dest, "wb") as f:
        total_bytes = int(r.headers.get("Content-Length") or 0)
        downloaded_bytes = 0
        last_progress_at = time.time()
        while True:
            chunk = r.read(8 * 1024 * 1024)
            if not chunk:
                break
            f.write(chunk)
            downloaded_bytes += len(chunk)
            if reporter is not None:
                now = time.time()
                if now - last_progress_at >= PROGRESS_INTERVAL:
                    if total_bytes > 0:
                        file_pct = int(100 * downloaded_bytes / total_bytes)
                        reporter.update(message="downloading {} ({}%)".format(file_path, file_pct))
                    else:
                        reporter.update(message="downloading {}".format(file_path))
                    last_progress_at = now


def download_hf(repo_id, revision, model_id):
    print("[hf] listing files for {}/{}".format(repo_id, revision), flush=True)
    write_progress(model_id, "RESOLVING", 0, message="listing files")
    write_heartbeat()

    files = list_hf_files(repo_id, revision)
    total = len(files)
    print("[hf] {} files to download".format(total), flush=True)
    cw_log('download.start', repo_id=repo_id, file_count=total)

    reporter = progress_reporter(model_id)
    reporter.update(phase="DOWNLOADING", percent=0, downloaded=0, total=total, message="starting download")
    reporter.start()
    try:
        for i, fp in enumerate(files, 1):
            print("[hf] [{}/{}] {}".format(i, total, fp), flush=True)
            reporter.update(
                downloaded=i - 1,
                percent=int(60 * (i - 1) / total) if total else 0,
                message="downloading {}".format(fp),
            )
            try:
                download_hf_file(repo_id, revision, fp, reporter)
            except Exception as e:
                cw_log('download.file.error', level='error', filename=fp, error=str(e))
                raise
            reporter.update(
                downloaded=i,
                percent=int(60 * i / total) if total else 0,
                message="downloaded {}/{} files".format(i, total),
            )
    finally:
        reporter.stop()

    cw_log('download.complete', file_count=total)
    print("[hf] download complete", flush=True)


def write_manifest(model_id):
    files = []
    for root, _, names in os.walk(LOCAL_DIR):
        for name in names:
            rel = os.path.relpath(os.path.join(root, name), LOCAL_DIR)
            files.append(rel)
    manifest = {
        "version": 1,
        "model_id": model_id,
        "file_count": len(files),
        "files": sorted(files),
        "staged_at": now_utc(),
    }
    manifest_key = model_manifest_key(model_id)
    with open("/tmp/manifest.json", "w") as f:
        json.dump(manifest, f)
    subprocess.run(
        ["aws", "s3api", "put-object",
        "--bucket", BUCKET,
        "--key", manifest_key,
        "--body", "/tmp/manifest.json",
        "--region", REGION,
        "--content-type", "application/json"],
        check=True)
    cw_log('manifest.write', key=manifest_key)
    print("[manifest] written for model {}".format(model_id), flush=True)


def manifest_exists(model_id):
    key = model_manifest_key(model_id)
    result = subprocess.run(
        ["aws", "s3api", "head-object",
         "--bucket", BUCKET, "--key", key, "--region", REGION],
        capture_output=True, text=True)
    return result.returncode == 0


def finish_task_already_staged(task_id, model_id):
    write_progress(model_id, "COMPLETED", 100, message="already staged")
    cw_log('task.skip_ready', task_id=task_id, model_id=model_id)
    finish_task(task_id, True)


import shutil

try:
    while True:
        q, _ = read_queue()
        cw_log('worker.start', queue_id=q.get('id', ''))
        write_heartbeat()
        queued = [t for t in q["tasks"] if t["status"] == "QUEUED"]
        if not queued:
            print("[worker] no queued tasks - shutting down", flush=True)
            break

        task = queued[0]
        task_id  = task["id"]
        model_id = task["model_id"]

        if manifest_exists(model_id):
            print("[worker] manifest already exists for {} - marking task succeeded".format(model_id), flush=True)
            if not claim_task(task_id, model_id):
                print("[worker] could not claim task - retrying", flush=True)
                time.sleep(3)
                continue
            finish_task_already_staged(task_id, model_id)
            continue

        src = task["source"]
        dst = task["destination"]

        print("[worker] claiming task {} for model {}".format(task_id, model_id), flush=True)
        if not claim_task(task_id, model_id):
            print("[worker] could not claim task - retrying", flush=True)
            time.sleep(3)
            continue
        cw_log('task.claim', task_id=task_id, model_id=model_id, source_type=src.get('type', ''))
        write_heartbeat()

        try:
            shutil.rmtree(LOCAL_DIR, ignore_errors=True)
            os.makedirs(LOCAL_DIR)

            if src["type"] == "hugging_face":
                hf      = src["hugging_face"]
                repo_id  = hf["repo_id"]
                revision = hf.get("revision") or "main"
                download_hf(repo_id, revision, model_id)
            else:
                raise Exception("unsupported source type: " + src["type"])

            prefix = dst["s3"]["prefix"]
            print("[worker] syncing to s3://{}/{}".format(BUCKET, prefix), flush=True)
            mark_phase_start()
            upload_reporter = progress_reporter(model_id)
            upload_reporter.update(phase="UPLOADING", percent=70, message="syncing to s3")
            upload_reporter.start()
            try:
                sync_result = subprocess.run(
                    ["aws", "s3", "sync", LOCAL_DIR + "/",
                    "s3://{}/{}".format(BUCKET, prefix),
                    "--region", REGION, "--no-progress", "--only-show-errors"],
                    capture_output=True, text=True)
            finally:
                upload_reporter.stop()
            if sync_result.returncode != 0:
                detail = (sync_result.stderr or sync_result.stdout or "").strip()
                if detail:
                    raise Exception("s3 sync failed (exit {}): {}".format(sync_result.returncode, detail))
                raise Exception("s3 sync failed with exit code {}".format(sync_result.returncode))
            cw_log('s3.sync.complete')
            write_progress(model_id, "VERIFYING", 95, message="writing manifest")
            write_heartbeat()

            write_manifest(model_id)
            write_progress(model_id, "COMPLETED", 100)
            write_heartbeat()
            cw_log('task.succeeded', task_id=task_id)
            finish_task(task_id, True)
            print("[worker] task {} succeeded".format(task_id), flush=True)

        except Exception as e:
            error_msg = str(e)
            print("[worker] task {} failed: {}".format(task_id, error_msg), flush=True)
            cw_log('task.failed', level='error', task_id=task_id, error=error_msg)
            finish_task(task_id, False, error_msg)

except Exception as e:
    import traceback
    cw_log('worker.exception', level='error', error=str(e), traceback=traceback.format_exc())
    raise
finally:
    delete_heartbeat()
    cw_log('worker.shutdown')
