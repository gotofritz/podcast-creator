#!/bin/bash
# scripts/new-episode.sh
# Interactive pipeline: triage Joplin notes, generate audio, publish.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/.."

echo "==> Selecting articles from Joplin..."
podcast select

echo "==> Generating audio + feed..."
podcast all

echo "==> Done. Check your GitHub Pages URL for the updated feed."
