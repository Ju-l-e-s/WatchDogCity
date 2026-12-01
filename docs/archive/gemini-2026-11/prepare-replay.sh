#!/bin/sh
# Assemble an offline historical replay from a local, authorized input set.
set -eu
umask 077

if [ "$#" -ne 1 ] || [ ! -d "$1" ]; then
    printf '%s\n' "Usage: $0 <répertoire privé des entrées historiques>" >&2
    exit 2
fi
inputs=$(CDPATH= cd -- "$1" && pwd)
archive_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(git -C "$archive_dir" rev-parse --show-toplevel)
case "$inputs/" in
    "$repo_dir/"*) printf '%s\n' "Placer les originaux hors du dépôt." >&2; exit 2 ;;
esac

# Verify the original inputs before making the temporary copy.
python3 - "$inputs" "$archive_dir" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

inputs, archive = map(Path, sys.argv[1:])
manifest = archive / 'lambdas/worker/corpus/fixtures/pilot-2026-11-text/manifest.json'
documents = json.loads(manifest.read_text())['documents']
checks = {f'pilot-2026-11/{name}': row['pdf_sha256'] for name, row in documents.items()}
name = 'D09-2026_127.pdf'
checks[f'pilot-2026-11-text/{name}.txt'] = documents[name]['text_sha256']
holdout = archive / 'lambdas/worker/corpus/holdout-01'
if (inputs / 'holdout-01').is_dir():
    for manifest in ('lot.sha256', 'complement.sha256'):
        for line in (holdout / manifest).read_text().splitlines():
            sha, file = line.split(maxsplit=1)
            if file.endswith('.pdf'):
                checks[f'holdout-01/{file}'] = sha
for file, expected in checks.items():
    path = inputs / file
    if not path.is_file() or hashlib.sha256(path.read_bytes()).hexdigest() != expected:
        sys.exit(f'Entrée d’origine manquante ou non conforme : {file}')
PY

replay_dir=$(mktemp -d)
mkdir -p "$replay_dir/lambdas/worker" "$replay_dir/lambdas/shared"
for module in worker shared; do
    cp "$repo_dir/lambdas/$module/"*.go "$repo_dir/lambdas/$module/go.mod" "$repo_dir/lambdas/$module/go.sum" "$replay_dir/lambdas/$module/"
done
cp -R "$repo_dir/lambdas/worker/corpus" "$replay_dir/lambdas/worker/"
cp -R "$archive_dir/lambdas/worker/." "$replay_dir/lambdas/worker/"
cp -R "$archive_dir/scripts" "$replay_dir/"
for file in D07-2026_125.pdf D09-2026_127.pdf D10-2026_128.pdf D23-2026_113.pdf; do
    cp "$inputs/pilot-2026-11/$file" "$replay_dir/lambdas/worker/corpus/fixtures/pilot-2026-11/"
done
cp "$inputs/pilot-2026-11-text/D09-2026_127.pdf.txt" "$replay_dir/lambdas/worker/corpus/fixtures/pilot-2026-11-text/"
if [ -d "$inputs/holdout-01" ]; then
    cp "$inputs/holdout-01/"H??.pdf "$replay_dir/lambdas/worker/corpus/holdout-01/"
fi
printf '%s\n' "$replay_dir"
