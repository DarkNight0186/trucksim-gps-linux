"""Security test against a real keyring. Run by security.sh, inside a private session bus."""
import atexit,json,os,subprocess,threading,time,urllib.request,urllib.error,sys
H=os.environ['HOME'];F=H+'/.config/trucksim-gps-linux/settings.json';B='http://127.0.0.1:31377';bad=0;L={'X-Local':'1'}
def check(n,ok,i=''):
    global bad;print('ok  ' if ok else 'FAIL',n,'' if ok else i);bad+=not ok
def call(p,d=None,dev=None,h={},m=None):
    h=dict(h);
    if dev:h['X-TSGPS-Device']=dev
    try:x=urllib.request.urlopen(urllib.request.Request(B+p,data=None if d is None else json.dumps(d).encode(),headers=h,method=m or ('GET' if d is None else 'POST')))
    except urllib.error.HTTPError as e:x=e
    b=x.read();return x.status,json.loads(b) if b[:1] in b'{[' else b,x.headers
def server():
    p=subprocess.Popen(['dist/trucksimgps-linux','run'],stdin=subprocess.DEVNULL,stdout=open(H+'/log','a'),stderr=subprocess.STDOUT);atexit.register(p.kill)
    for _ in range(80):
        try:
            if not call('/local/state',h=L)[1]['starting']:return p
        except OSError:pass
        time.sleep(.1)
    raise SystemExit(open(H+'/log').read())
def stop(p):p.terminate();p.wait()
def unlock(pw='pw'):subprocess.run(['gnome-keyring-daemon','--unlock','--components=secrets'],input=pw.encode(),stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
S=lambda:json.load(open(F));T='/api/ets2/telemetry';A,C,D='aa'*16,'cc'*16,'dd'*16
def decide(what,id,after=1):threading.Timer(after,lambda:call(f'/local/{what}?id={id}',{},h=L)).start()
def link(id):return call('/api/pair/complete-lan',{'deviceId':id,'deviceName':'P'})
# 0.2.0 file with a plain key, read without a keyring
os.makedirs(os.path.dirname(F));KEY='A'*43
json.dump({'pcId':'ab'*16,'linkedDevices':[{'deviceId':A,'deviceKey':KEY,'name':'old','addedAt':'2026-12-25T10:00:00Z','lastSeenAt':'2026-12-25T10:00:00Z','lastMethod':'direct'}],'removedDevices':{}},open(F,'w'))
unlock();time.sleep(1.5);p=server();d=S()['linkedDevices'][0]
check('old key is encrypted on start','deviceKey' not in d and d['sealedKey'] and KEY not in open(F).read(),d)
check('page shows the keyring',call('/local/state',h=L)[1]['keyring'])
check('linked device keeps working',call(T,dev=A)[0]==200)
found=subprocess.run(['secret-tool','search','application','trucksim-gps-linux'],capture_output=True,text=True,errors='replace',timeout=10);check('master key is in the keyring','device keys' in found.stdout+found.stderr,found)
check('file mode 600',oct(os.stat(F).st_mode)[-3:]=='600')
r=call(T,dev=C);check('stranger gets no data',r[:2]==(403,{'error':'approval_required'}),r);check('stranger cannot lift a block',call(T,dev=C,h={'X-TSGPS-Pair':'new'})[0]==403)
check('game files, players, voice refused',[call(x,dev=C)[0] for x in('/api/game/profiles?game=ets2','/api/truckersmp/players')]==[403,403] and call('/api/voice/clips',{},dev=C)[0]==403)
w=call('/local/state',h=L)[1]['pending'];check('stranger is on the control page',[x['id'] for x in w]==[C],w)
check('approving needs the page itself',call('/local/approve?id='+C,{})[0]==403 and call('/local/approve?id='+C,{},h={**L,'Host':'evil.example'})[0]==404)
t=time.time();decide('approve',C);r=link(C);check('linking waits for approval',r[0]==200 and len(r[1]['deviceKey'])==43 and .8<time.time()-t<3,r)
check('new key is encrypted too',r[1]['deviceKey'] not in open(F).read() and all('deviceKey' not in d for d in S()['linkedDevices']))
decide('refuse',A);r=link(A);check('taking over a linked device needs approval',r[0]==403,r);check('its real owner stays linked',call(T,dev=A)[0]==200)
decide('refuse',D);r=link(D);check('refused',r[0]==403,r);r=link(D);check('refused device does not nag',r[0]==403 and not call('/local/state',h=L)[1]['pending'])
t=time.time();r=link('ee'*16);check('no answer means no',r[0]==403 and 18<time.time()-t<23,(r,time.time()-t))
for i in range(40):call(T,dev=f'{i:032x}')
check('request list is capped',len(call('/local/state',h=L)[1]['pending'])==20)
call('/local/pair',{},h=L);check('code lasts 2 minutes',110<call('/local/state',h=L)[1]['qrSeconds']<=120)
stop(p);p=server();check('survives a restart',call(T,dev=C)[0]==200 and call('/api/pair/warmup',{},dev=C)[0]==200);stop(p)
s=S();x=s['linkedDevices'];x[0]['sealedKey'],x[1]['sealedKey']=x[1]['sealedKey'],x[0]['sealedKey'];json.dump(s,open(F,'w'));p=server();check('swapped keys are not accepted',call('/api/pair/warmup',{},dev=C)[0]==404);stop(p)
e=dict(os.environ);os.environ['DBUS_SESSION_BUS_ADDRESS']='unix:path=/nonexistent';p=server();check('starts without a keyring, and says so',not call('/local/state',h=L)[1]['keyring'] and call('/api/pair/warmup',{},dev=A)[0]==404);n=len(S()['linkedDevices']);check('keeps the encrypted keys for later',n==2 and all(d['sealedKey'] for d in S()['linkedDevices']));stop(p)
print('FAILED' if bad else 'ALL PASSED',bad);sys.exit(bad>0)
