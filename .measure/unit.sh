#!/bin/bash
# unit.sh LABEL COUNT: TestTreeStoreConcurrentSameIDPuts run COUNT times
# (each run is 20 rounds x 8 TreeStores x 12 Puts = 1920 same-ID Puts);
# reports how many runs failed and how many Puts failed in all.
set -u
L=$1; N=$2
out=$(mktemp)
go test ./store/ -run '^TestTreeStoreConcurrentSameIDPuts$' -count="$N" -v -timeout 45m > "$out" 2>&1
rc=$?
pass=$(grep -c -- '--- PASS: TestTreeStoreConcurrentSameIDPuts' "$out")
fail=$(grep -c -- '--- FAIL: TestTreeStoreConcurrentSameIDPuts' "$out")
puts=$(grep -oE '[0-9]+ of [0-9]+ same-ID Puts failed' "$out" | awk '{s += $1} END {print s + 0}')
other=$(grep -cE 'an ID is missing|temp files left' "$out")
echo "$L unit | go test rc $rc | runs passed $pass, failed $fail | Puts failed $puts of $((N * 1920)) | missing-ID or temp-left failures $other | first: $(grep -m1 -oE '[0-9]+ of [0-9]+ same-ID Puts failed.*' "$out" | cut -c1-600)"
