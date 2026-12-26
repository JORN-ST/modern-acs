#!/bin/bash
set -e
cd "$(dirname "$0")/.."
export PATH=$PATH:/usr/local/go/bin
echo "== go vet =="
CGO_ENABLED=1 go vet ./...
echo "== go test =="
CGO_ENABLED=1 go test -count=1 -v ./...
echo "== build =="
CGO_ENABLED=1 go build -o /tmp/modern-acs-ci .
echo "== smoke HTTP =="
/tmp/modern-acs-ci > /tmp/acs-ci.log 2>&1 &
PID=$!
trap "kill $PID" EXIT
sleep 1
curl -sf http://127.0.0.1:8080/api/status
echo
curl -sf -X POST --data '<soap:Envelope><soap:Header><cwmp:ID>CI-1</cwmp:ID></soap:Header><soap:Body><cwmp:Inform/></soap:Body></soap:Envelope>' http://127.0.0.1:8080/cwmp | grep -q InformResponse
curl -sf http://127.0.0.1:8080/api/devices | grep -q CI-1
curl -sf -o /dev/null http://127.0.0.1:8080/
echo "CI PASS"
