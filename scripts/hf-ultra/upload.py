#!/usr/bin/env python3
"""Uploads a folder of converted models to a Hugging Face model repo.

The token comes from HF_TOKEN. The repo is created when it does not exist.
"""
import argparse
import os
from pathlib import Path

from huggingface_hub import HfApi


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True, help="Hugging Face repo id")
    parser.add_argument("--dir", required=True, type=Path, help="folder to upload")
    parser.add_argument("--message", default="Convert and quantize the Ultra aligner")
    args = parser.parse_args()

    token = os.environ.get("HF_TOKEN", "")
    if not token:
        raise SystemExit("HF_TOKEN is not set")
    if not args.dir.is_dir():
        raise SystemExit(f"{args.dir} is not a folder")

    api = HfApi(token=token)
    api.create_repo(repo_id=args.repo, repo_type="model", exist_ok=True)
    api.upload_folder(
        repo_id=args.repo,
        repo_type="model",
        folder_path=str(args.dir),
        commit_message=args.message,
    )
    print(f"uploaded {args.dir} to https://huggingface.co/{args.repo}")


if __name__ == "__main__":
    main()
