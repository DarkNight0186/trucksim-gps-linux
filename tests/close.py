"""Closing the terminal must end the program, however the terminal starts it."""
import os,pty,signal,subprocess,sys,tempfile,time,fcntl,termios,urllib.request
B=os.path.join(os.path.dirname(os.path.abspath(__file__)),'../dist/trucksimgps-linux');bad=0
env={**os.environ,'HOME':tempfile.mkdtemp()};[env.pop(k,None) for k in('XDG_CONFIG_HOME','XDG_DATA_HOME','XDG_CACHE_HOME')]
def up():
    try:urllib.request.urlopen('http://127.0.0.1:31377/',timeout=1);return True
    except OSError:return False
def check(n,ok):
    global bad;print('ok  ' if ok else 'FAIL',n);bad+=not ok
def run(name,args,controlling,ignore,end,stays=False):
    m,s=pty.openpty()
    def pre():
        os.setsid()
        if controlling:fcntl.ioctl(0,termios.TIOCSCTTY,0)
        if ignore:signal.signal(signal.SIGHUP,signal.SIG_IGN)
    std=subprocess.DEVNULL if stays else s
    p=subprocess.Popen([B,'run',*args],stdin=std,stdout=std,stderr=std,env=env,preexec_fn=pre,close_fds=True);os.close(s)
    time.sleep(1.5);started=up() and p.poll() is None
    end(p,m);time.sleep(1);gone=p.poll() is not None and not up()
    check(name,started and gone!=stays)
    if p.poll() is None:p.kill()
    p.wait()
close=lambda p,m:os.close(m)
for a in([],['--open']):
    t=' '.join(a) or 'no option'
    run(f'window closed ({t})',a,True,False,close)
    run(f'window closed, hangup signal ignored ({t})',a,True,True,close)
    run(f'window closed, not the controlling terminal ({t})',a,False,True,close)
run('Ctrl+C',[],True,False,lambda p,m:os.write(m,b'\x03'))
run('without a terminal it keeps running',[],False,False,close,True)
print('FAILED' if bad else 'ALL PASSED',bad);sys.exit(bad>0)
