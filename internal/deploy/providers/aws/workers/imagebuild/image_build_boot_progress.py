import datetime
import json
import os
import subprocess
import tempfile


def main():
    task_key = os.environ.get("LVX_TASK_KEY", "")
    if not task_key:
        return
    bucket = os.environ["LVX_STAGING_BUCKET"]
    region = os.environ["LVX_REGION"]
    with tempfile.TemporaryDirectory(prefix="lvx-build-task-") as task_directory:
        task_path = os.path.join(task_directory, "task.json")
        result = subprocess.run([
            "aws", "s3api", "get-object",
            "--bucket", bucket,
            "--key", task_key,
            "--region", region,
            task_path,
        ], capture_output=True, text=True)
        if result.returncode != 0:
            return
        with open(task_path, encoding="utf-8") as task_file:
            task = json.load(task_file)

    updated_at = datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")
    task["progress"] = {
        "phase": os.environ.get("LVX_BOOT_PHASE", "BOOTING"),
        "percent": int(os.environ.get("LVX_BOOT_PERCENT", "2") or "2"),
        "message": os.environ.get("LVX_BOOT_MSG", ""),
        "updated_at": updated_at,
    }
    task["updated_at"] = updated_at
    subprocess.run([
        "aws", "s3api", "put-object",
        "--bucket", bucket,
        "--key", task_key,
        "--body", "/dev/stdin",
        "--content-type", "application/json",
        "--region", region,
    ], input=json.dumps(task), capture_output=True, text=True)


if __name__ == "__main__":
    main()
