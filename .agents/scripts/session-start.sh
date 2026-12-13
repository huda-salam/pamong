#!/usr/bin/env bash
set -euo pipefail

# Hook working directory adalah folder tempat hooks.json berada (.agents/).
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

# Buang stdin agar pipe bersih
cat >/dev/null || true

BRANCH="$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo 'unknown')"
HEAD_COMMIT="$(git log -1 --format='%h %s' 2>/dev/null || echo 'unknown')"
DIRTY_COUNT="$(git status --porcelain 2>/dev/null | wc -l | tr -d ' ')"
GO_VER="$(go version 2>/dev/null | awk '{print $3}' || echo 'unknown')"

PG_STATE="down"
if (echo > /dev/tcp/127.0.0.1/5433) >/dev/null 2>&1; then
  PG_STATE="up (:5433)"
fi

MSG="[Pamong Workspace Status] branch=${BRANCH} | head=${HEAD_COMMIT} | dirty_files=${DIRTY_COUNT} | go=${GO_VER} | test_postgres_5433=${PG_STATE}. Rujuk AGENTS.md & ROADMAP.md (DoD Aturan 11 live-wiring & Aturan 12 kontrak sambungan/durabilitas)."

python3 -c 'import json, sys; print(json.dumps({"injectSteps": [{"systemMessage": {"systemMessage": sys.argv[1]}}]}))' "$MSG" 2>/dev/null || echo '{}'
