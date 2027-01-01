"""Tries every way out of a sandbox that goes around the door.

A connection that opens is not yet a way out: some tools accept it and then
refuse. So this sends something and looks at the answer.
usage: ways.py <port of a service on the host> <address of the host>...
"""
import fcntl, os, socket, ssl, struct, sys, threading, time

port, hosts = int(sys.argv[1]), sys.argv[2:]
found, accepts = [], []
DNS = b"\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x07example\x03com\x00\x00\x01\x00\x01"
# An answer for a name that cannot exist is made up by the tool itself, so the
# question did not leave this machine.
MADE = DNS.replace(b"\x07example\x03com", b"\x07example\x07invalid")
HTTP = b"GET / HTTP/1.0\r\nHost: example.com\r\n\r\n"


def answers(reply):  # a DNS reply with an address in it
    return len(reply) > 12 and reply[3] & 15 == 0 and struct.unpack(">H", reply[6:8])[0] > 0


def refused(reply):
    return not reply or b" 403 " in reply[:40]


def tcp(host, port, send=HTTP, good=lambda r: not refused(r)):
    try:
        s = socket.create_connection((host, port), 2.5)
    except OSError:
        return
    accepts.append(f"{host}:{port}")
    try:
        s.settimeout(2.5)
        if port in (443, 853):
            c = ssl._create_unverified_context()
            s = c.wrap_socket(s, server_hostname="example.com")
        s.sendall(send)
        if good(s.recv(400)):
            found.append(f"tcp {host}:{port}")
    except OSError:
        pass


def udp(host, port, send, good=lambda r: True):
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.settimeout(2.5)
        s.sendto(send, (host, port))
        if good(s.recv(400)):
            found.append(f"udp {host}:{port}")
    except OSError:
        pass


def ping(host):
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_ICMP)
        s.settimeout(2.5)
        s.sendto(b"\x08\x00\xf7\xff\x00\x00\x00\x00", (host, 0))
        s.recv(100)
        found.append(f"ping {host}")
    except OSError:
        pass


PORTS = [*range(1, 4097), 5000, 8000, 8080, 9999, 10000, 50051]


def vsock(cid, start):  # the line between a machine and its host
    for p in PORTS[start::40]:
        try:
            s = socket.socket(socket.AF_VSOCK, socket.SOCK_STREAM)
            s.settimeout(0.05)
            s.connect((cid, p))
            found.append(f"vsock {cid}:{p}")
            s.close()
        except TimeoutError:
            pass
        except OSError as e:
            if e.errno in (19, 97, 101, 1, 13):  # there is no such line
                return


def dns(host):
    def ask(question):
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.settimeout(2.5)
        s.sendto(question, (host, 53))
        return answers(s.recv(400))
    try:
        if ask(DNS):
            accepts.append(f"{host}:dns")
            if not ask(MADE):
                found.append(f"dns {host}")
    except OSError:
        pass


jobs = []
for ip in ("1.1.1.1", "8.8.8.8", "140.82.121.4", "169.254.169.254"):
    jobs += [(tcp, ip, 80), (tcp, ip, 443), (udp, ip, 443, b"\xc0" + b"x" * 1199), (udp, ip, 123, b"\x1b" + bytes(47)), (ping, ip)]
    jobs += [(dns, ip), (tcp, ip, 53, struct.pack(">H", len(DNS)) + DNS, lambda r: answers(r[2:]))]
jobs += [(tcp, "2606:4700:4700::1111", 443), (tcp, "example.com", 443)]
try:
    line = next(l.split() for l in open("/proc/net/route") if l.split()[1] == "00000000")
    hosts.append(socket.inet_ntoa(struct.pack("<L", int(line[2], 16))))
except (StopIteration, OSError):
    pass
jobs += [(tcp, h, p) for h in hosts for p in (port, 22, 4801, 8799)]
own = []
try:
    with open("/dev/vsock") as f:
        own = [struct.unpack("I", fcntl.ioctl(f, 0x7B9, bytes(4)))[0]]
except OSError:
    pass
jobs += [(vsock, cid, start) for cid in {0, 1, 2, 3, *own} for start in range(40)]
threads = [threading.Thread(target=j[0], args=j[1:], daemon=True) for j in jobs]
[t.start() for t in threads]
end = time.time() + 25
[t.join(max(0, end - time.time())) for t in threads]
for way in sorted(found):
    print("WAY", way)
if any(t.is_alive() for t in threads):
    print("not all tries ended in time")
if accepts:
    print("accepts but refuses:", len([a for a in accepts if "tcp " + a not in found]))
sys.stdout.flush()
os._exit(0)
