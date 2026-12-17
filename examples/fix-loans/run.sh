#!/usr/bin/env bash
# Usage: run.sh check <csv> | run.sh return <csv> <id>...
# CSV: id,book,status,returned_on
set -euo pipefail

action=$1 csv=$2
shift 2
case $action in
  check) # open loans that already have a return date
    awk -F, 'NR == 1 || ($3 == "open" && $4 != "")' "$csv" ;;
  return)
    new=$(mktemp "$csv.XXXXXX")
    awk -F, -v OFS=, -v ids=" $* " 'NR > 1 && index(ids, " " $1 " ") { $3 = "returned" } { print }' "$csv" > "$new"
    mv "$new" "$csv"
    echo "Changed: $*" ;;
  *) echo "unknown action: $action" >&2; exit 2 ;;
esac
