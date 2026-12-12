#!/bin/bash
# same-id.sh C4 PROCS ROUNDS FILES POOL LABEL
#
# PROCS parallel `c4 id -s` processes into one fresh store, ROUNDS times.
# Each process scans its own copy of one tree: FILES files whose contents
# come from POOL distinct values, in 8 folders, every copy with the same
# names and times. So every process stores the same C4 IDs (the POOL
# contents, the 8 folder listings and the root's) at about the same time.
#
# Reports: processes that exited non-zero (a spurious failure: the bytes are
# the same, another process stores them), their first error line, and rounds
# whose store ended without every object or with a temp file left.
set -u
C4=$1; PROCS=$2; ROUNDS=$3; FILES=$4; POOL=$5; LABEL=$6
W=$(mktemp -d)
export HOME=$W/home USERPROFILE=$W/home TZ=UTC
mkdir -p "$HOME" "$W/src"
i=0
while [ "$i" -lt "$FILES" ]; do
  d="$W/src/d$((i % 8))"
  [ -d "$d" ] || mkdir "$d"
  printf 'same-id content %d\n' $((i % POOL)) > "$d/f$i"
  i=$((i + 1))
done
find "$W/src" -exec touch -t 202103040506 {} +
for k in $(seq 1 "$PROCS"); do cp -Rp "$W/src" "$W/t$k"; done

C4_STORE="$W/ref" "$C4" id -s "$W/t1" > /dev/null 2> "$W/ref.err" || { echo "$LABEL: the serial reference run failed: $(head -1 "$W/ref.err")"; exit 2; }
REF=$(find "$W/ref" -type f ! -name '.ingest.*' | wc -l | tr -d ' ')

fails=0; runs=0; bad=0; first=""; start=$(date +%s)
for r in $(seq 1 "$ROUNDS"); do
  st="$W/st$r"
  for k in $(seq 1 "$PROCS"); do
    ( C4_STORE="$st" "$C4" id -s "$W/t$k" > "$W/o$k" 2> "$W/e$k"; echo $? > "$W/rc$k" ) &
  done
  wait
  for k in $(seq 1 "$PROCS"); do
    runs=$((runs + 1))
    if [ "$(cat "$W/rc$k")" != 0 ]; then
      fails=$((fails + 1))
      [ -n "$first" ] || first="round $r: $(grep -v '^stored:' "$W/e$k" | head -2 | tr '\n' ' ')"
    fi
  done
  objs=$(find "$st" -type f ! -name '.ingest.*' | wc -l | tr -d ' ')
  temps=$(find "$st" -name '.ingest.*' | wc -l | tr -d ' ')
  if [ "$objs" != "$REF" ] || [ "$temps" != 0 ]; then
    bad=$((bad + 1))
    echo "$LABEL round $r: $objs objects (want $REF), $temps temps left"
  fi
  rm -rf "$st"
done
echo "$LABEL | procs $PROCS, rounds $ROUNDS, files $FILES, distinct contents $POOL, objects per store $REF | failed processes $fails of $runs | rounds missing an object or leaving a temp: $bad | $(( $(date +%s) - start ))s | first error: ${first:-none}"
