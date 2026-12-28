"""One-shot macOS supervisor for the reviewed inference recovery scenario."""

import argparse
import calendar
import fcntl
import hashlib
import json
import os
from pathlib import Path
import plistlib
import runpy
import signal
import subprocess
import time

SOURCE = Path(__file__).resolve().parents[1]
PREFIX = "LVX_E2E_AWS_"
PRIMARY = "TestInferenceRecoveryAWS"
CLEANUP = "TestInferenceRecoveryCleanupAWS"
FINAL_STEP = "cascade cleanup and absence"
PATH = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
LIMITS = {
    "PREFLIGHT_INSTANCE_TYPE": "g6.2xlarge",
    "MAX_GPU_INSTANCES": "1", "MAX_GVT_VCPUS": "8", "REQUIRE_DOCKER_HUB_TOKEN": "1",
    "WORKLOAD_MANIFEST": "vllm-0.34.0.json", "WORKLOAD_ROW": "general-g6",
    "WORKLOAD_CEILING_USD": "50", "WORKLOAD_HOURLY_CENTS": "300",
    "WORKLOAD_FIXED_CENTS": "1500", "WORKLOAD_RESERVE_CENTS": "1000",
    "WORKLOAD_CLEANUP_MINUTES": "120",
}
BINDINGS = {"PROJECT_DIR", "EXPECT_PROJECT_ID", "EXPECT_PROJECT_NAME", "EXPECT_ACCOUNT_ID", "EXPECT_REGION",
            "EXPECT_PROFILE", "WORKLOAD_REVISION", "WORKLOAD_RUNTIME_DIGEST", "WORKLOAD_EVIDENCE_DIR"}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def utc(seconds):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(seconds))


def private(path):
    info = path.lstat()
    require(not path.is_symlink() and info.st_uid == os.getuid() and not info.st_mode & 0o077,
            "Expected a private, operator-owned path")


def validate(settings):
    require(set(settings) == {PREFIX + k for k in BINDINGS.union(LIMITS)}
            and all(isinstance(v, str) and v.strip() for v in settings.values())
            and settings[PREFIX + "EXPECT_REGION"] in {"us-east-1", "us-east-2", "us-west-2"}
            and all(settings[PREFIX + k] == v for k, v in LIMITS.items()),
            "Run settings differ from the reviewed scope")


def records(path):
    if path.is_file():
        for line in path.read_bytes().splitlines(keepends=True):
            if line.endswith(b"\n"):
                yield json.loads(line)


def acquire(lease):
    try:
        fcntl.flock(lease, fcntl.LOCK_EX | fcntl.LOCK_NB)
        return True
    except BlockingIOError:
        return False


def job(label, sheet):
    return {"Label": label, "RunAtLoad": True, "KeepAlive": {"SuccessfulExit": False},
            "ProgramArguments": ["/usr/bin/caffeinate", "-i", "/usr/bin/python3", "-B",
                                 str(Path(__file__).resolve()), str(sheet), "_watch"],
            "EnvironmentVariables": {"PATH": PATH, "HOME": str(Path.home())}}


def passed(log, test):
    return any(line.startswith("--- PASS: " + test + " (") for line in log.read_text().splitlines())


class Recovery:
    def __init__(self, sheet):
        self.sheet = sheet.parent.resolve() / sheet.name
        self.root = self.sheet.parent
        self.state = self.root / "supervision"
        self.journal = self.state / "watch.jsonl"
        self.evidence = self.root / "evidence"
        self.progress = self.evidence / "progress.jsonl"
        for path in (self.root, self.sheet, self.evidence):
            private(path)
        self.data = json.loads(self.sheet.read_bytes())
        self.settings = self.data["settings"]
        validate(self.settings)
        require(self.data["runner"] == PRIMARY and self.data["work_hours"] == 8
                and Path(self.data["candidate_directory"]) == SOURCE == self.root / "candidate"
                and Path(self.settings[PREFIX + "WORKLOAD_EVIDENCE_DIR"]) == self.evidence,
                "Unexpected candidate or evidence binding")

    def verify(self, starting):
        expected = {"../lvx", "../lvx-auth-linux-amd64", "../recovery.test",
                    "test/e2e/testdata/qualification/campaigns/vllm-0.34.0.json"}
        for line in self.data["checksums"]:
            digest, name = line.split("  ", 1)
            require(name in expected and hashlib.sha256((SOURCE / name).read_bytes()).hexdigest() == digest,
                    "Frozen artifact mismatch")
            expected.remove(name)
        require(not expected, "Missing frozen artifacts")
        if starting:
            require(not self.state.exists() and not any(self.evidence.iterdir()), "Run already used")
            require(subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=SOURCE).decode().strip()
                    == self.data["candidate"] and not subprocess.check_output(
                        ["git", "status", "--porcelain"], cwd=SOURCE), "Candidate has changed")

    def event(self, status):
        with self.journal.open("a") as log:
            log.write(json.dumps({"time": utc(time.time()), "status": status}) + "\n")
            log.flush()
            os.fsync(log)

    def environment(self, cleanup):
        region = self.settings[PREFIX + "EXPECT_REGION"]
        env = dict(self.settings, HOME=str(Path.home()), PATH=PATH, NO_COLOR="1",
                   AWS_PROFILE=self.settings[PREFIX + "EXPECT_PROFILE"], AWS_REGION=region,
                   LVX_E2E_AWS="1", LVX_E2E_AWS_RECOVERY_CLI=str(self.root / "lvx"),
                   LVX_E2E_AWS_WORKLOAD_APPROVED_MINUTES="480",
                   LVX_E2E_AWS_WORKLOAD_STARTED_UTC=utc(self.start),
                   LVX_E2E_AWS_WORKLOAD_DEADLINE_UTC=utc(self.start + 8 * 3600))
        if cleanup:
            env[PREFIX + "RUN_RECOVERY_CLEANUP"] = "1"
            return env
        env[PREFIX + "RUN_INFERENCE_RECOVERY"] = "1"
        env[PREFIX + "RECOVERY_SUPERVISED"] = "1"
        for line in self.data["checksums"]:
            digest, name = line.split("  ", 1)
            if name in ("../lvx", "../lvx-auth-linux-amd64"):
                key = "CLI" if name == "../lvx" else "SIDECAR"
                env[PREFIX + "RECOVERY_" + key + "_SHA256"] = digest
        env.update(json.loads(subprocess.check_output(
            ["go", "env", "-json", "GOCACHE", "GOPATH", "GOMODCACHE"], cwd=SOURCE, env=env)))
        helpers = runpy.run_path(str(SOURCE / "scripts/qualification-env.py"))
        config = helpers["load_config"](Path.home() / ".config/lvx-deploy/qualification.json")
        # The run sheet identifies the approved region. The locator supplies
        # the operator profile and token source and keeps its normal default.
        return helpers["child_environment"](dict(config, region=region), env, True, False)

    def spawn(self, test, lease, env, log):
        with log.open("xb") as output:
            return subprocess.Popen([str(self.root / "recovery.test"), "-test.run=^" + test + "$",
                                     "-test.count=1", "-test.v", "-test.timeout=12h"],
                                    cwd=SOURCE / "test/e2e", env=env, start_new_session=True,
                                    pass_fds=(lease.fileno(),), stdin=subprocess.DEVNULL,
                                    stdout=output, stderr=subprocess.STDOUT)

    def run(self, approval):
        require(approval and approval == self.data["candidate"], "Explicit candidate approval required")
        self.verify(True)
        self.start = int(time.time())
        env = self.environment(False)
        self.state.mkdir(mode=0o700)
        (self.state / "start").write_text(str(self.start))
        label = "com.lvxdeploy.recovery." + os.urandom(8).hex()
        plist = self.state / (label + ".plist")
        plist.write_bytes(plistlib.dumps(job(label, self.sheet)))
        log = self.state / "runner.log"
        with (self.state / "lease").open("xb") as lease:
            require(acquire(lease), "Cannot reserve worker lease")
            subprocess.run(["/bin/launchctl", "bootstrap", "gui/" + str(os.getuid()), str(plist)],
                           check=True, timeout=30)
            for _ in range(60):
                if any(e["status"] == "ready" for e in records(self.journal)):
                    break
                time.sleep(0.5)
            else:
                raise RuntimeError("Watchdog unavailable. No test launched")
            worker = self.spawn(PRIMARY, lease, env, log)
            (self.state / "pid").write_text(str(worker.pid))
        # Closing our copy leaves the lock held by the worker if this session disappears.
        return worker.wait() == 0 and passed(log, PRIMARY)

    def stop_worker(self):
        pid_file = self.state / "pid"
        if not pid_file.exists():
            return
        pid = int(pid_file.read_text())
        expected = str(self.root / "recovery.test") + " -test.run=^" + PRIMARY + "$ "
        for sig in (signal.SIGTERM, signal.SIGKILL):
            result = subprocess.run(["/bin/ps", "-ww", "-p", str(pid), "-o", "command="],
                                    capture_output=True, text=True, timeout=10)
            if result.returncode or not result.stdout.strip().startswith(expected):
                return
            try:
                if os.getpgid(pid) != pid:
                    return
                os.killpg(pid, sig)
            except ProcessLookupError:
                return
            time.sleep(2)

    def fallback(self, lease, end):
        for attempt in range(3):
            log = self.state / ("cleanup-%d.log" % attempt)
            if log.exists():
                if passed(log, CLEANUP):
                    return True
                continue
            if time.time() >= end:
                break
            self.event("attempting scoped cleanup")
            proc = self.spawn(CLEANUP, lease, self.environment(True), log)
            try:
                if proc.wait(timeout=max(0, end - time.time())) == 0 and passed(log, CLEANUP):
                    return True
            except subprocess.TimeoutExpired:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
                break
            if attempt < 2:
                time.sleep(min(60, max(0, end - time.time())))
        return False

    def supervise(self, lease):
        deadline = self.start + 8 * 3600
        end = deadline + 2 * 3600
        beat = 0
        while True:
            now = time.time()
            idle = acquire(lease)
            steps = list(records(self.progress))
            last = steps[-1] if steps else {}
            cleaning = last.get("step") == FINAL_STEP
            if cleaning and last["status"] == "PASS":
                return "scenario cleanup verified"
            if cleaning:
                for step in steps:
                    if step.get("step") == FINAL_STEP and step.get("status") == "RUNNING" and step.get("time"):
                        began = calendar.timegm(time.strptime(step["time"], "%Y-%m-%dT%H:%M:%SZ"))
                        end = min(end, began + 7200)
                        break
            if idle:
                if not steps:
                    return "stopped before first step"
                # Persist the reserve across launchd restarts and interrupted attempts.
                reserve = self.state / "cleanup-until"
                if not reserve.exists():
                    reserve.write_text(str(min(now + 7200, end)))
                if self.fallback(lease, min(float(reserve.read_text()), end)):
                    return "fallback cleanup verified"
                return "manual review required"
            if now >= end:
                self.stop_worker()
                return "manual review required"
            if now >= deadline + 60 and not cleaning:
                self.event("work deadline exceeded")
                self.stop_worker()
            if now >= beat:
                self.event("monitoring")
                beat = now + 60
            time.sleep(5)

    def watch(self):
        private(self.state)
        self.start = int((self.state / "start").read_text())
        if (self.state / "finished").exists():
            return
        require(self.start <= time.time(), "Invalid start time")
        self.verify(False)
        with (self.state / "lease").open("r+b") as lease:
            self.event("ready")
            outcome = self.supervise(lease)
            self.event(outcome)
            (self.state / "finished").write_text(outcome)

    def status(self):
        for path in (self.journal, self.progress):
            events = list(records(path))
            if events:
                print(json.dumps(events[-1]))
        if not self.state.exists():
            print("Unarmed")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sheet", type=Path)
    parser.add_argument("action", choices=["check", "status", "run", "_watch"])
    parser.add_argument("--approve")
    args = parser.parse_args()
    recovery = Recovery(args.sheet)
    if args.action == "check":
        recovery.verify(True)
        print("Offline checks passed. Unarmed.")
    elif args.action == "run":
        if not recovery.run(args.approve):
            raise SystemExit("Scenario failed or skipped. Check supervision and cleanup status.")
    elif args.action == "_watch":
        recovery.watch()
    else:
        recovery.status()


if __name__ == "__main__":
    main()
