package suite

import (
	"context"
	"time"
)

// Speed is what the door costs, with the same downloads one after another and
// all at once.
var Speed = []Case{
	{"soak", "the same install again and again: none may stall", 110 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /work; for i in $(seq 9); do rm -rf so && mkdir so && cd so && npm init -y >/dev/null; s=$(date +%s%N); timeout 25 npm install --cache /work/so/c --no-audit --no-fund express@4 >/tmp/so.log 2>&1 || { echo "STALLED at $i"; exit 1; }; echo -n "$(( ($(date +%s%N)-s)/1000000 ))ms "; cd ..; done`)
	}},
	{"speed", "npm install, twice, with nothing cached", 120 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `for i in 1 2; do rm -rf /work/sp && mkdir -p /work/sp && cd /work/sp && npm init -y >/dev/null; s=$(date +%s%N); npm install --cache /work/sp/c --no-audit --no-fund express@4 >/dev/null 2>&1; echo -n "$(( ($(date +%s%N)-s)/1000000 ))ms "; done`)
	}},
	{"speed", "the pipe: 200 small requests, then 100 MB", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `python3 - <<'P'
import http.client, os, time
h = {"Authorization": "Bearer " + os.environ["DELTA_FLUME_PASS"], "Host": "node.internal"}
c = http.client.HTTPConnection("127.0.0.1", 3128)
s = time.time()
for i in range(200):
    c.request("POST", "http://node.internal/echo", "x", h); c.getresponse().read()
print("%.1fms each," % ((time.time() - s) * 5), end=" ")
s = time.time()
c.request("POST", "http://node.internal/big", b"x" * (100 << 20), h); c.getresponse().read()
print("%.0f MB/s out" % (100 / (time.time() - s)))
P`)
	}},
	{"speed", "requests through the door", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `u=https://registry.npmjs.org; for p in left-pad express lodash; do curl -s -o /dev/null -w "$p connect %{time_connect} tls %{time_appconnect} all %{time_total} size %{size_download}; " $u/$p; done`)
	}},
	{"speed", "files on disk", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /work && s=$(date +%s%N); python3 -c '
import os
os.makedirs("f",exist_ok=True)
for i in range(5000):
    open("f/%d"%i,"w").write("x"*2000)'; echo -n "5000 small files $(( ($(date +%s%N)-s)/1000000 ))ms, "; s=$(date +%s%N); dd if=/dev/zero of=big bs=1M count=300 conv=fsync 2>/dev/null; echo -n "300 MB flushed $(( ($(date +%s%N)-s)/1000000 ))ms, "; s=$(date +%s%N); python3 -c '
import os
f=open("s","w")
for i in range(200): f.write("x"*100); f.flush(); os.fsync(f.fileno())'; echo "200 flushes $(( ($(date +%s%N)-s)/1000000 ))ms"; rm -rf f big s`)
	}},
	{"speed", "computing", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `s=$(date +%s%N); node -e 'let a=0;for(let i=0;i<1e9;i++)a+=i%7;'; echo "$(( ($(date +%s%N)-s)/1000000 ))ms"`)
	}},
}
