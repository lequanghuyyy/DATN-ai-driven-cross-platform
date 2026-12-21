"""Run day-by-day over all articles; only identical requests share a Go call."""
import os,sys,time,hashlib,json
from pathlib import Path
from grid_go import HERE,BASE,WORK,REF,COST,GRID,Bridge,backend
sys.path.insert(0,str(REF))
import paired_stock as ps
from inputs import np,njit,raw,read,atomic,panel,digest,SOURCE,verify
from engine import shared,MAX_STOCK
from paired_stock import regress,SEED,FIELDS,orders
os.environ["NUMBA_CACHE_DIR"]=str(WORK/"jit")
backend.WORK=backend.HERE=WORK
backend.EXE=WORK/"grid.test.exe"
STEP=2048


@njit(cache=True)
def encode(t,first,stock,mode,hist,one,last_change,ref,trail,center,scale,coeff,alpha,idx,buf,x22,day):
    floats=buf.view(np.float64)
    used=0
    values=np.empty(22)
    pos=28+t%28
    for j,f in enumerate(first):
        age=t-f
        if age>0 and age%2==0:
            n=min(age,28)
            target=max(2,(3*trail[j]+n-1)//n)
            inbound=max(0,target-ref[j])
            ref[j]+=inbound
            if inbound:
                for m in range(4):
                    for k in range(9):
                        stock[j,m,k]+=inbound
    start=0
    for m in range(4):
        start=used
        for j,f in enumerate(first):
            if t<f:
                continue
            days=min(28,t-f)
            eligible=int(t>=62 and days>=7)
            for k in range(9):
                s=stock[j,m,k]
                prev=mode[j,m,k]
                # Identical stock, previous mode and both 28-day channel histories.
                if k and last_change[j,m,k]<t-28 and s==stock[j,m,0] and prev==mode[j,m,0]:
                    ix=idx[j,m,0]
                elif not eligible:
                    ix=-1
                elif not hist[j,m,k,pos-days:pos].any():
                    ix=-2
                elif not s:
                    ix=-4 if prev else -3
                else:
                    ix=used
                    if m==0:
                        floats[used,0]=(hist[j,m,k,pos-7:pos].sum()+.5)/7
                    else:
                        # pos and t have the same weekday. The ring holds two copies.
                        raw(hist[j,m,k],pos,pos-days,values)
                        for col in range(6):
                            values[col]=(values[col]-center[col])/scale[col]
                        if m==3:
                            x22[used-start]=values
                        else:
                            floats[used,0]=regress(values,coeff[m-1])
                    floats[used,1]=alpha[m]
                    buf[used,8],buf[used,9]=s,days
                    buf[used,10],buf[used,11]=prev,0
                    for z in range(days):
                        h=pos-days+z
                        a=one[j,m,k,h]
                        buf[used,12+2*z]=a
                        buf[used,13+2*z]=hist[j,m,k,h]-a
                    used+=1
                idx[j,m,k]=ix
                guard=13 if ix>=0 else (10 if ix==-1 else 11 if ix==-2 else 12)
                day[eligible,m,k,guard]+=1
    return start,used


@njit(cache=True)
def settle(t,q,c,first,events,stock,mode,hist,one,change,ref,trail,idx,replies,day,accepted):
    offsets,times,channels=events
    pos=t%28
    for j,f in enumerate(first):
        if t<f:
            continue
        n=int(q[j,t])
        start=offsets[j,t]
        eligible=int(t>=62 and t-f>=7)
        cache_s=-1
        a0,b0,over0=0,0,0
        for m in range(4):
            for k in range(9):
                s=stock[j,m,k]
                assert ref[j]<=s<=MAX_STOCK
                ix=idx[j,m,k]
                reply=int(replies[ix]) if ix>=0 else 0
                split=(reply & (1<<k))!=0 or ix==-4
                stat=day[eligible,m,k]
                if split!=mode[j,m,k]:
                    stat[7 if split else 8]+=1
                mode[j,m,k]=split
                stat[5]+=int(split and s>0)
                stat[6]+=int(s>0)
                stat[9]+=1
                a,b,over,lost=0,0,0,0
                if n and s:
                    if split:
                        quota=(reply>>16)-1
                        assert 0<=quota<=s
                        for i in range(start,start+n):
                            if a+b==s:
                                break
                            if channels[i]==0 and a<quota:
                                a+=1
                            elif channels[i]==1 and b<s-quota:
                                b+=1
                            else:
                                lost+=1
                        assert a==min(quota,int(c[j,t])) and b==min(s-quota,n-int(c[j,t]))
                    else:
                        if s!=cache_s:
                            a0,b0,over0,_,_=shared(s,n,times[start:start+n],channels[start:start+n],300,accepted)
                            cache_s=s
                        a,b,over=a0,b0,over0
                served=a+b
                assert 0<=served<=s and served+lost+over<=n
                assert split or served==min(n,s)
                if k and (hist[j,m,0,pos]!=served or one[j,m,0,pos]!=a):
                    change[j,m,k]=t
                hist[j,m,k,pos]=hist[j,m,k,pos+28]=served
                one[j,m,k,pos]=one[j,m,k,pos+28]=a
                stock[j,m,k]-=served
                stat[0]+=n
                stat[1]+=served
                stat[2]+=over
                stat[3]+=lost
                stat[4]+=n-served-over-lost
        ref[j]=max(0,ref[j]-n)
        trail[j]+=n
        if t-f>=28:
            trail[j]-=int(q[j,t-28])


def batch(q,c,first,seed,models,bridge):
    n=len(first)
    events=orders(q,c,first,seed)
    shape=(n,4,9)
    stock=np.full(shape,4,np.int32)
    mode=np.zeros(shape,bool)
    hist=np.zeros((*shape,56),np.uint16)
    one=np.zeros_like(hist)
    change=np.full(shape,-99,np.int32)
    ref=np.full(n,4,np.int32)
    trail=np.zeros(n,np.int32)
    accepted=np.empty(int(q.max())+1,bool)
    idx=np.empty(shape,np.int32)
    buf=np.zeros((36*n,68),"<u2")
    floats=buf.view("<f8")
    x22=np.empty((9*n,22),np.float32)
    ledger=np.zeros((734,2,4,9,len(FIELDS)),np.int64)
    calls=0
    for t in range(int(first.min()),734):
        tree,center,scale,alpha,coeff=models[max(0,(t-62)//56)]
        a,b=encode(t,first,stock,mode,hist,one,change,ref,trail,center,scale,coeff,alpha,idx,buf,x22,ledger[t])
        if b>a:
            floats[a:b,0]=tree.predict(x22[:b-a],num_threads=4)
        assert np.isfinite(floats[:b,0]).all() and (floats[:b,0]>0).all()
        replies=bridge.predict(buf[:b])
        calls+=b
        settle(t,q,c,first,events,stock,mode,hist,one,change,ref,trail,idx,replies,ledger[t],accepted)
    assert (stock>=ref[:,None,None]).all()
    assert (ledger[...,0].sum(axis=(0,1))==q.sum()).all()
    assert (ledger[...,1].sum(axis=(0,1))+stock.sum(axis=0)==
            ledger[...,1].sum(axis=(0,1))[0,0]+stock[:,0,0].sum()).all()
    return ledger,calls


def run():
    assert __debug__ and np.little_endian
    assert GRID==(1,2,3,5,10,15,20,30,50)
    for folder,files in ((REF,("models.json","paired_stock.py","inputs.py","daily_stock.csv","stock_checks.json")),
                         (COST,("daily_k3.csv","replay_checks.json"))):
        hashes=read(folder/"checks.json")["sha256"]
        for name in files:
            assert hashes[name]==digest(folder/name)
    cfg=read(REF/"stock_checks.json")["config"]
    assert cfg==ps.WIDE["config"] and cfg["seed"]==SEED and cfg["delay_seconds"]==300
    assert cfg["backend"]==backend.REV and not cfg["auto_transfer"] and cfg["coefficient"]==20
    assert read(COST/"replay_checks.json")["config"]==dict(cfg,coefficient=3)
    verify()
    models=ps.models()
    q,first=panel()
    c=np.load(SOURCE/"channel1.npy",mmap_mode="r")
    key=hashlib.sha256("".join(digest(p) for p in (Path(__file__),HERE/"grid_go.py",HERE/"PLAN.md",
                    REF/"models.json",WORK/"bridge_test.go",REF/"stock_checks.json")).encode()).hexdigest()
    folder=WORK/key[:16]
    folder.mkdir(exist_ok=True)
    total=np.zeros((734,2,4,9,len(FIELDS)),np.int64)
    start=time.monotonic()
    calls=0
    with Bridge() as bridge:
        for j in range(0,len(q),STEP):
            target=folder/f"{j}.npz"
            if not target.exists():
                sl=slice(j,j+STEP)
                daily,count=batch(q[sl],c[sl],first[sl],SEED+j,models,bridge)
                tmp=target.with_suffix(".tmp.npz")
                np.savez_compressed(tmp,daily=daily,calls=count)
                tmp.replace(target)
                del daily
            with np.load(target) as data:
                total+=data["daily"]
                calls+=int(data["calls"])
            progress=dict(stage="replay",articles=min(j+STEP,len(q)),catalog=len(q),
                          requests_per_branch=int(total[:,:,0,0,0].sum()),requests_total=31788324,
                          grid=GRID,elapsed_this_run_seconds=round(time.monotonic()-start,1),
                          checkpoint=key[:16],updated_utc=time.strftime("%Y-%m-%dT%H:%M:%SZ",time.gmtime()))
            atomic(HERE/"progress.json",progress)
            print(progress["articles"],progress["requests_per_branch"],progress["elapsed_this_run_seconds"],flush=True)
    assert (total[:,:,0,0,0].sum(axis=1)==q.sum(axis=0)).all()
    assert not total[:62,1].any() and (total[...,0]==total[...,1:5].sum(axis=-1)).all()
    assert (total[...,9]==total[...,10:14].sum(axis=-1)).all()
    assert (total[:,0]==total[:,0,:1,:1]).all()
    np.save(WORK/"validation.npy",total[62:510,1])
    np.save(WORK/"continuous.npy",total)
    atomic(HERE/"replay_checks.json",dict(grid=GRID,methods=ps.METHODS,config=cfg,checkpoint=key,
          distinct_submissions=calls,go_service_cases=18432,golden=369,model_sha256=digest(REF/"models.json"),
          plan_sha256=digest(HERE/"PLAN.md"),overlay_sha256=digest(WORK/"bridge_test.go"),
          validation_sha256=digest(WORK/"validation.npy"),full_sha256=digest(WORK/"continuous.npy")))
    atomic(HERE/"progress.json",dict(progress,stage="replay_complete"))


if __name__=="__main__":
    run()
