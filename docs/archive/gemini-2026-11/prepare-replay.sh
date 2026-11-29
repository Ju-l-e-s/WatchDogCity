#!/bin/sh
# Assemble the historical Worker in a temporary directory. No services are called.
set -eu

archive_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_dir=$(git -C "$archive_dir" rev-parse --show-toplevel)
replay_dir=$(mktemp -d)
baseline=3cd305a969d493c7240cadb8927a78370d8df1be

git -C "$repo_dir" archive --output="$replay_dir/baseline.tar" "$baseline" lambdas/worker lambdas/shared
tar -xf "$replay_dir/baseline.tar" -C "$replay_dir"
cp -R "$archive_dir/lambdas/worker/." "$replay_dir/lambdas/worker/"
cp -R "$archive_dir/scripts" "$replay_dir/"
cp "$repo_dir/lambdas/worker/source_facts_pilot_test.go" "$replay_dir/lambdas/worker/"
cp "$repo_dir/lambdas/worker/corpus/pilot_2026-11.json" "$replay_dir/lambdas/worker/corpus/"
cp "$repo_dir"/lambdas/worker/corpus/fixtures/pilot-2026-11/*.pdf "$replay_dir/lambdas/worker/corpus/fixtures/pilot-2026-11/"

printf '%s\n' "$replay_dir"
