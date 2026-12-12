#!/bin/bash
# progress.sh LABEL COUNT: scan's TestWithProgress run COUNT times; reports
# how many runs failed and the first failure line.
set -u
L=$1; N=$2
out=$(mktemp)
go test ./scan/ -run '^TestWithProgress$' -count="$N" -v -timeout 45m > "$out" 2>&1
rc=$?
pass=$(grep -c -- '--- PASS: TestWithProgress ' "$out")
fail=$(grep -c -- '--- FAIL: TestWithProgress ' "$out")
echo "$L progress | go test rc $rc | runs passed $pass, failed $fail | first: $(grep -m1 -E 'progress_test.go:[0-9]+:' "$out" | sed 's/^ *//' | cut -c1-200)"
