#!/usr/bin/env bash
# scripts/ci/notify-slack.sh
# Sends a Slack notification using chat.postMessage (via Bot token) or incoming webhook.
# Configurable via environment variables or CLI options.

set -euo pipefail

# Resolve script directory and repo root
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

# Read SLACK_TOKEN from environment, or Gitea/GitHub secrets/vars
SLACK_TOKEN="${SLACK_TOKEN:-}"
SLACK_CHANNEL="${SLACK_CHANNEL:-}"
SLACK_WEBHOOK_URL="${SLACK_WEBHOOK_URL:-}"
STATUS="${STATUS:-${1:-success}}"
MESSAGE="${MESSAGE:-${2:-}}"
WORKFLOW_NAME="${WORKFLOW_NAME:-${GITHUB_WORKFLOW:-${GITEA_WORKFLOW:-CI}}}"
JOB_NAME="${JOB_NAME:-${GITHUB_JOB:-${GITEA_JOB:-}}}"
REPO="${REPO:-${GITHUB_REPOSITORY:-${GITEA_REPOSITORY:-}}}"
REF="${REF:-${GITHUB_REF_NAME:-${GITHUB_REF:-${GITEA_REF:-}}}}"
SHA="${SHA:-${GITHUB_SHA:-${GITEA_SHA:-}}}"
RUN_ID="${RUN_ID:-${GITHUB_RUN_ID:-${GITEA_RUN_ID:-}}}"
SERVER_URL="${SERVER_URL:-${GITHUB_SERVER_URL:-${GITEA_SERVER_URL:-https://github.com}}}"

if [[ -z "${SLACK_TOKEN}" && -z "${SLACK_WEBHOOK_URL}" ]]; then
  echo "Slack notification skipped: neither SLACK_TOKEN nor SLACK_WEBHOOK_URL is set."
  exit 0
fi

SHORT_SHA="${SHA:0:7}"
RUN_URL="${SERVER_URL}/${REPO}/actions/runs/${RUN_ID}"
if [[ -z "${RUN_ID}" || -z "${REPO}" ]]; then
  RUN_URL=""
fi

case "${STATUS,,}" in
  success)
    COLOR="#2EB886"
    EMOJI="✅"
    TITLE="Workflow Succeeded"
    ;;
  failure|failed)
    COLOR="#A30200"
    EMOJI="❌"
    TITLE="Workflow Failed"
    ;;
  cancelled|canceled)
    COLOR="#DAA038"
    EMOJI="⚠️"
    TITLE="Workflow Cancelled"
    ;;
  *)
    COLOR="#808080"
    EMOJI="ℹ️"
    TITLE="Workflow Notification"
    ;;
esac

python3 - <<EOF
import json
import os
import sys
import urllib.request
import urllib.error

slack_token = os.environ.get("SLACK_TOKEN", "").strip()
slack_channel = os.environ.get("SLACK_CHANNEL", "").strip()
slack_webhook = os.environ.get("SLACK_WEBHOOK_URL", "").strip()
status = os.environ.get("STATUS", "success").capitalize()
emoji = os.environ.get("EMOJI", "")
title = os.environ.get("TITLE", "Workflow Notification")
color = os.environ.get("COLOR", "#808080")
workflow_name = os.environ.get("WORKFLOW_NAME", "Workflow")
job_name = os.environ.get("JOB_NAME", "")
repo = os.environ.get("REPO", "")
ref = os.environ.get("REF", "")
short_sha = os.environ.get("SHORT_SHA", "")
run_url = os.environ.get("RUN_URL", "")
custom_msg = os.environ.get("MESSAGE", "").strip()

fields = []
if repo:
    fields.append({"title": "Repository", "value": repo, "short": True})
if ref:
    fields.append({"title": "Branch/Ref", "value": ref, "short": True})
if short_sha:
    fields.append({"title": "Commit", "value": short_sha, "short": True})
if job_name:
    fields.append({"title": "Job", "value": job_name, "short": True})

text_summary = f"{emoji} *{workflow_name}* - {status}"
if custom_msg:
    text_summary += f"\n{custom_msg}"
if run_url:
    text_summary += f"\n<{run_url}|View Workflow Run>"

attachment = {
    "color": color,
    "title": f"{emoji} {title}: {workflow_name}",
    "title_link": run_url if run_url else None,
    "fields": fields,
    "text": custom_msg if custom_msg else f"Status: *{status}*",
    "footer": "Nimbus CI Notification",
}
attachment = {k: v for k, v in attachment.items() if v is not None}

payload = {
    "attachments": [attachment]
}

if slack_channel:
    payload["channel"] = slack_channel

data = json.dumps(payload).encode("utf-8")

try:
    if slack_token:
        # Chat API
        if not slack_channel:
            print("Warning: SLACK_TOKEN provided without SLACK_CHANNEL, falling back or checking webhook", file=sys.stderr)
        req = urllib.request.Request(
            "https://slack.com/api/chat.postMessage",
            data=data,
            headers={
                "Content-Type": "application/json; charset=utf-8",
                "Authorization": f"Bearer {slack_token}"
            }
        )
        with urllib.request.urlopen(req) as resp:
            resp_body = json.loads(resp.read().decode("utf-8"))
            if not resp_body.get("ok"):
                print(f"Error sending Slack notification via API: {resp_body.get('error')}", file=sys.stderr)
                sys.exit(0)
            print("Slack notification delivered successfully via Bot API.")
    elif slack_webhook:
        req = urllib.request.Request(
            slack_webhook,
            data=data,
            headers={"Content-Type": "application/json; charset=utf-8"}
        )
        with urllib.request.urlopen(req) as resp:
            print("Slack notification delivered successfully via Incoming Webhook.")
except Exception as e:
    print(f"Failed to deliver Slack notification: {e}", file=sys.stderr)
    # Don't fail the CI job just because notification failed
    sys.exit(0)
EOF
