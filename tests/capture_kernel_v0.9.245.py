"""FoXray v0.9.245: isolated Linux TUN rp_filter regression."""
import fcntl
import os
import select
import socket
import struct
import subprocess
import sys
import threading

def run(*args):
    return subprocess.check_output(args, text=True).strip()

def checksum(raw):
    if len(raw) % 2: raw += b'\0'
    value = sum(struct.unpack('!' + 'H' * (len(raw)//2), raw))
    while value >> 16: value = (value & 65535) + (value >> 16)
    return (~value) & 65535

def packet(src, dst, protocol, payload):
    header = struct.pack('!BBHHHBBH4s4s', 0x45, 0, 20+len(payload), 0, 0, 64, protocol, 0, src, dst)
    return header[:10] + struct.pack('!H', checksum(header)) + header[12:] + payload

def main():
    if '--isolated' not in sys.argv:
        if os.geteuid() != 0: raise RuntimeError('requires root')
        os.execvp('unshare', ['unshare', '--net', sys.executable, __file__, '--isolated'])
    # Everything below runs in a fresh network namespace; no host sysctls change.
    run('ip', 'link', 'set', 'lo', 'up')
    run('ip', 'link', 'add', 'internet', 'type', 'dummy')
    run('ip', 'link', 'set', 'internet', 'up')
    run('ip', 'route', 'add', 'default', 'dev', 'internet')
    run('sysctl', '-qw', 'net.ipv4.conf.all.rp_filter=1')
    run('sysctl', '-qw', 'net.ipv4.conf.default.rp_filter=1')
    run('sysctl', '-qw', 'net.ipv4.conf.internet.rp_filter=1')
    for iteration in range(2):
        with open('/dev/net/tun', 'r+b', buffering=0) as tun:
            fcntl.ioctl(tun, 0x400454ca, struct.pack('16sH', b'vpm-tun', 0x1001))
            run('ip', 'addr', 'add', '10.244.0.1/32', 'dev', 'vpm-tun')
            run('ip', 'link', 'set', 'vpm-tun', 'up')
            run('ip', 'route', 'add', 'default', 'dev', 'vpm-tun', 'table', '16080')
            run('ip', 'rule', 'add', 'pref', '16080', 'tos', '4', 'lookup', '16080')
            stop = threading.Event()
            def peer():
                while not stop.is_set():
                    if not select.select([tun], [], [], .1)[0]: continue
                    raw = os.read(tun.fileno(), 65535)
                    ihl = (raw[0] & 15)*4
                    src, dst, proto = raw[12:16], raw[16:20], raw[9]
                    data = raw[ihl:]
                    if proto == 17:
                        sport,dport,length,_ = struct.unpack('!HHHH', data[:8])
                        answer = struct.pack('!HHHH',dport,sport,length,0)+data[8:]
                    elif proto == 6 and len(data)>=20:
                        sport,dport,seq,ack,off,flags,window,_,urgent=struct.unpack('!HHIIBBHHH',data[:20])
                        if flags & 2:
                            answer = struct.pack('!HHIIBBHHH',dport,sport,12345,seq+1,0x50,0x12,65535,0,0)
                            pseudo=dst+src+struct.pack('!BBH',0,6,len(answer))
                            answer=answer[:16]+struct.pack('!H',checksum(pseudo+answer))+answer[18:]
                        else: continue
                    else: continue
                    os.write(tun.fileno(),packet(dst,src,proto,answer))
            worker=threading.Thread(target=peer,daemon=True); worker.start()
            try:
                for value in [1,2]:
                    run('sysctl','-qw','net.ipv4.conf.vpm-tun.rp_filter='+str(value))
                    for proto in [socket.SOCK_DGRAM,socket.SOCK_STREAM]:
                        with socket.socket(socket.AF_INET,proto) as client:
                            client.setsockopt(socket.IPPROTO_IP,socket.IP_TOS,4)
                            client.settimeout(.7)
                            passed=False
                            try:
                                client.connect(('198.18.0.2',8443))
                                if proto==socket.SOCK_DGRAM:
                                    client.send(b'foxray'); passed=client.recv(100)==b'foxray'
                                else: passed=True
                            except (TimeoutError,OSError): pass
                            assert passed == (value==2), (iteration,value,proto,passed)
                assert run('sysctl','-n','net.ipv4.conf.all.rp_filter')=='1'
                assert run('sysctl','-n','net.ipv4.conf.default.rp_filter')=='1'
                assert run('sysctl','-n','net.ipv4.conf.internet.rp_filter')=='1'
            finally:
                stop.set();worker.join(1)
                run('ip','rule','del','pref','16080')
        # Closing the sole TUN descriptor removes it; repeat with a new ifindex.
    print('v0.9.245 kernel PASS: strict drops TCP/UDP; loose accepts; recreation and global=1 verified')

if __name__=='__main__': main()
