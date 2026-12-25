"""Voice test: plays the app's part and compares what the sound server records. Needs numpy, cryptography, pulseaudio-utils."""
import json,os,hmac,hashlib,base64,struct,subprocess,time,urllib.request,urllib.error,sys
import numpy as np
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
B='http://127.0.0.1:31377';DEV='cd'*16;bad=0
E=lambda b:base64.urlsafe_b64encode(b).decode().rstrip('=');D=lambda s:base64.urlsafe_b64decode(s+'='*(-len(s)%4))
def post(p,d,h={}):
    r=urllib.request.Request(B+p,data=json.dumps(d).encode(),headers={'X-TSGPS-Device':DEV,**h},method='POST')
    try: x=urllib.request.urlopen(r)
    except urllib.error.HTTPError as e: x=e
    return x.status,json.loads(x.read())
def check(n,ok,i=''):
    global bad;print('ok  ' if ok else 'FAIL',n,'' if ok else i);bad+=not ok
def rec(sec,act):
    f='/tmp/rec.raw';p=subprocess.Popen(['parec','-d','null.monitor','--format=s16le','--rate=44100','--channels=1','--latency-msec=20',f]);time.sleep(.5)
    r=act();time.sleep(sec);p.terminate();p.wait();b=open(f,'rb').read();return r,np.frombuffer(b[:len(b)//2*2],dtype='<i2').astype(float)
def loud(x):
    i=np.nonzero(abs(x)>300)[0];return (len(i) and (i[-1]-i[0])/44100,abs(x).max() if len(x) else 0)
def hz(x):
    x=x[abs(x).cumsum()>0];f=abs(np.fft.rfft(x*np.hanning(len(x))));return f.argmax()*44100/len(x)
warm=subprocess.Popen(['pacat','-d','null','--raw','--latency-msec=20','/dev/zero']);time.sleep(2.5) # keeps the virtual speaker awake, like real hardware
check('unapproved device cannot play',post('/api/voice/play',{'ids':['a'*32]})==(403,{'error':'approval_required'}))
import threading;threading.Timer(1,lambda:post('/local/approve?id='+DEV,{},{'X-Local':'1'})).start()
me=post('/api/pair/complete-lan',{'deviceId':DEV,'deviceName':'Voice phone'})[1];dk=D(me['deviceKey']);ck=os.urandom(32)
check('play before hello',post('/api/voice/play',{'ids':['a'*32]})==(401,{'error':'hello_required'}))
def hello(pc=None):
    k=hmac.new(hmac.new(b'\0'*32,dk,hashlib.sha256).digest(),b'tsgps-voice-v1\x01',hashlib.sha256).digest();n=os.urandom(12)
    return post('/api/voice/hello',{'pcId':pc or me['pcId'],'env':E(n+AESGCM(k).encrypt(n,json.dumps({'cacheKey':E(ck)}).encode(),None))})
check('hello for another PC refused',hello('0'*32)[0]==403);h=hello();check('hello',h==(200,{'v':1,'ids':[]}),h)
def clip(id,codec,rate,skip,valid,data):
    n=os.urandom(12);return {'id':id,'blob':E(n+AESGCM(ck).encrypt(n,b'TSGC'+struct.pack('<BBIIIB',1,codec,rate,skip,valid,len(id))+id.encode()+data,None))}
tone=(np.sin(2*np.pi*500*np.arange(44100)/44100)*12000).astype('<i2').tobytes();T,M='1'*32,'2'*32
mp3=open(os.path.join(os.path.dirname(__file__) or '.','../server/testdata/voice_tone.mp3'),'rb').read()
m=post('/api/voice/play',{'ids':[T]});check('missing clip named',m==(409,{'error':'missing','ids':[T]}),m)
c=post('/api/voice/clips',{'clips':[clip(T,2,44100,0,44100,tone),clip(M,1,44100,1105,22050,mp3),{'id':'3'*32,'blob':E(b'x'*60)}]});check('upload',c==(200,{'stored':[T,M],'rejected':['3'*32]}),c)
check('hello lists clips',sorted(hello()[1]['ids'])==[T,M])
r,x=rec(1.7,lambda:post('/api/voice/play',{'reqId':'a','ids':[T],'gain':1}));print('    ',r,loud(x),round(hz(x)));check('tone is heard: length, level, pitch',r[1]['durationMs']==1000 and abs(loud(x)[0]-1)<.03 and abs(loud(x)[1]-12000)<200 and abs(hz(x)-500)<3 and r[1]['startMs']<100)
r,x=rec(1.9,lambda:post('/api/voice/play',{'reqId':'b','ids':[M],'thenId':M,'thenPauseMs':300,'gain':.5}));print('    ',r,loud(x));check('MP3 clips with a pause',r[1]['durationMs']==1300 and abs(loud(x)[0]-1.3)<.03)
fx={'id':'arena','values':{'in':0,'out':0},'seed':7,'sounds':{}}
r,x=rec(1.9,lambda:post('/api/voice/play',{'reqId':'c','ids':[T],'fx':fx}));print('    ',r,loud(x),round(hz(x)));check('effect lowers the voice and adds echo',r[0]==200 and r[1]['durationMs']==1240 and hz(x)<430,r)
check('effect without its sound refused',post('/api/voice/play',{'ids':[T],'fx':{**fx,'values':{'in':1}}})[0]==400)
def stopping():
    a=post('/api/voice/play',{'reqId':'d','ids':[T]});time.sleep(.3);post('/api/voice/stop',{'reqId':'other','fadeMs':0});time.sleep(.1);return post('/api/voice/stop',{'reqId':'d','fadeMs':100})
r,x=rec(1.2,stopping);print('    ',r,loud(x));check('stop fades out early',.4<loud(x)[0]<.85)
check('stopped prompt stays stopped',post('/api/voice/play',{'reqId':'d','ids':[T]})==(410,{'error':'cancelled'}))
r,x=rec(1.3,lambda:(post('/api/voice/play',{'reqId':'e','ids':[T]}),post('/api/voice/effect',{'id':M})));print('    ',r,loud(x));check('prompt and effect overlap',r[1]==(200,{'durationMs':500}))
r,x=rec(1.2,lambda:post('/local/sound',{},{'X-Local':'1'}));check('test sound button',r[0]==200 and loud(x)[1]>2000,(r,loud(x)))
p='/local/remove?id='+DEV;d=os.path.join(os.environ['HOME'],'.cache/trucksim-gps-linux/voice',DEV);was=os.path.isdir(d);post(p,{},{'X-Local':'1'});check('removing the device deletes its clips',was and not os.path.exists(d))
warm.kill()
print('FAILED' if bad else 'ALL PASSED',bad);sys.exit(bad>0)
