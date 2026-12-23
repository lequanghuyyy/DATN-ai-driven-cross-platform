"""One family of 64 paired, full-period, two-sided tests per block length."""
from analyze import (REF,HERE,METHODS,ledgers,read,save,output,LOSSES,digest,K,np,sys,combinations)
sys.path.insert(0,str(REF))
from inference import draws,block_sums,holm,pvalue,B,LENGTHS,SEED


def hypotheses():
    for loss in LOSSES:
        for r in (3,20):
            for k in K:
                for a,b in combinations(range(4),2):
                    yield loss,r,k,a,k,b
            for a in range(4):
                yield loss,r,20,a,3,a


def run():
    assert __debug__ and (B,SEED,LENGTHS)==(49999,19830921,(14,7,28))
    x={k:v.sum(axis=1) for k,v in ledgers().items()}
    def costs(loss,r,k,i):
        return r*x[k][:,i,2]+x[k][:,i,14 if loss=="net" else 3]
    specs=list(hypotheses())
    assert len(set(specs))==len(specs)==64
    daily=np.column_stack([x[20][:,0,0]]+[costs(loss,r,k2,b)-costs(loss,r,k1,a)
                          for loss,r,k1,a,k2,b in specs])
    total=daily.sum(axis=0)
    rows=[]
    for length in LENGTHS:
        boot=block_sums(daily,length,draws(734,length))
        ps=[pvalue(boot[:,j],total[j]) for j in range(1,65)]
        adjusted=holm(ps)
        for j,(loss,r,k1,a,k2,b) in enumerate(specs,1):
            low,high=np.quantile(boot[:,j],[.025,.975])
            lo,hi=np.quantile(1000*boot[:,j]/boot[:,0],[.025,.975])
            s1=int(costs(loss,r,k1,a).sum())
            s2=int(costs(loss,r,k2,b).sum())
            assert s2-s1==total[j]
            rows.append(dict(id=j,block=length,loss=loss,r=r,from_k=k1,from_model=METHODS[a],
                 to_k=k2,to_model=METHODS[b],from_total=s1,to_total=s2,delta=s2-s1,
                 low95=low,high95=high,per_1000=1000*(s2-s1)/total[0],low95_per_1000=lo,high95_per_1000=hi,
                 p_raw=ps[j-1],p_holm=adjusted[j-1],reject=bool(adjusted[j-1]<=.05)))
    for row in rows:
        row["robust"]=all(s["reject"] for s in rows if s["id"]==row["id"])
    output("tests.csv",rows)
    save("tests.json",dict(replicates=B,seed=SEED,primary_block=14,holm_family_size=64,
                           plan_sha256=digest(HERE/"PLAN.md"),rows=rows))
    for length in LENGTHS:
        print(length,sum(t["reject"] for t in rows if t["block"]==length))
    print("robust",sum(t["robust"] for t in rows[:64]))


if __name__=="__main__":
    run()
