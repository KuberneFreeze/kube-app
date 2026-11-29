#!/usr/bin/env bash
# HTTP load during a rollout: N workers request URL in a loop for DURATION
# seconds, then the script prints the status codes and the versions that
# answered (X-App-Version header). Exit code 1 if any request failed.
# Usage: scripts/load.sh <url> [duration-seconds] [workers]
#   e.g. scripts/load.sh https://app.203-0-113-10.sslip.io/api/counter/count 120 4
set -euo pipefail

url=${1:?usage: $0 <url> [duration-seconds] [workers]}
duration=${2:-120}
workers=${3:-4}
# Staging certificates are not trusted by default: INSECURE=1 to skip the check.
curl_tls=()
[[ ${INSECURE:-0} == 1 ]] && curl_tls=(--insecure)

out=$(mktemp -d)
trap 'rm -r -- "$out"' EXIT
end=$((SECONDS + duration))

worker() {
  local log=$1
  while ((SECONDS < end)); do
    # One line per request: <unix time> <status> <version>. Status 000 means
    # no HTTP answer at all (connection refused or reset, timeout).
    curl -s -o /dev/null --max-time 5 "${curl_tls[@]}" \
      -w "$(date +%s) %{http_code} %header{x-app-version}\n" "$url" >>"$log" || true
  done
}

echo "load: $workers workers, ${duration}s, $url"
for i in $(seq 1 "$workers"); do
  worker "$out/worker-$i.log" &
done

# Live view: one line every 5 s with the versions seen in that interval.
while ((SECONDS < end)); do
  sleep 5
  now=$(date +%s)
  cat "$out"/worker-*.log 2>/dev/null \
    | awk -v from=$((now - 5)) -v at="$(date +%H:%M:%S)" \
        '$1 >= from { seen[$3 == "" ? "-" : $3]++; if ($2 !~ /^2/) err++ }
        END { printf "  %s  errors=%d  versions:", at, err; for (v in seen) printf " %s=%d", v, seen[v]; print "" }'
done
wait

all=$(cat "$out"/worker-*.log)
total=$(wc -l <<<"$all")
errors=$(awk '$2 !~ /^2/' <<<"$all" | wc -l)
echo
echo "requests: $total, errors: $errors"
echo "status codes:"; awk '{ print "  " $2 }' <<<"$all" | sort | uniq -c
echo "versions:"; awk '{ print "  " ($3 == "" ? "-" : $3) }' <<<"$all" | sort | uniq -c
if ((errors > 0)); then
  echo "FAIL: $errors request(s) without a 2xx answer"
  exit 1
fi
echo "OK: no error during the run"
