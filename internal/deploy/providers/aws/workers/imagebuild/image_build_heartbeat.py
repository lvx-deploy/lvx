import datetime
import json
import os
import subprocess


# Keep in sync with image_build_worker.py and internal/defaults/defaults.go.
PRODUCT_SLUG = "lvx-deploy"
CONTROL_PREFIX = f".{PRODUCT_SLUG}/"


def main():
    image_id = os.environ.get("LVX_IMAGE_ID", "")
    if not image_id:
        return
    body = json.dumps({
        "worker_id": image_id,
        "updated_at": datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z"),
        "phase": os.environ.get("LVX_HB_PHASE", "BOOTING"),
        "message": os.environ.get("LVX_HB_MSG", ""),
    })
    subprocess.run([
        "aws", "s3api", "put-object",
        "--bucket", os.environ["LVX_STAGING_BUCKET"],
        "--key", f"{CONTROL_PREFIX}workers/image-build/{image_id}.json",
        "--body", "/dev/stdin",
        "--content-type", "application/json",
        "--region", os.environ["LVX_REGION"],
    ], input=body, capture_output=True, text=True)


if __name__ == "__main__":
    main()
