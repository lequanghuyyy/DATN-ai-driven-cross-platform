"""Optional secondary check with the original raw batch caches after selection."""
from choose import WORK,HERE,GRID,read,save,np,digest,REF,COST


def main():
    assert __debug__
    info=read(HERE/"replay_checks.json")
    assert read(HERE/"locked.json")["validation_sha256"]==info["validation_sha256"]
    src=WORK/info["checkpoint"][:16]
    key3="".join(digest(p)[:10] for p in (COST/"replay3.py",WORK.parent/COST.name/"bridge_test.go",
                                         REF/"models.json",REF/"paired_stock.py"))
    key20=digest(REF/"models.json")[:16]+digest(REF/"paired_stock.py")[:12]
    cache={3:WORK.parent/COST.name/key3,20:WORK.parent/REF.name/key20}
    counts=[]
    for j in range(0,105542,6144):
        stop=min(j+6144,105542)
        merged=np.zeros((734,2,4,9,14),np.int64)
        for start in range(j,stop,2048):
            with np.load(src/f"{start}.npz") as f:
                merged+=f["daily"]
        for k,old in cache.items():
            with np.load(old/f"{j}.npz") as f:
                np.testing.assert_array_equal(merged[:,:,:,GRID.index(k)],f["daily"][:,:,:4])
        counts.append(dict(start=j,stop=stop,requests=int(merged[:,:,0,0,0].sum())))
    assert sum(c["requests"] for c in counts)==31788324
    save(HERE/"batch_checks.json",dict(matched=counts,original={k:v.name for k,v in cache.items()},
                                      checkpoint=src.name,fields=14,policies=4,days=734,subsets=2))
    print(len(counts),"original batches matched at both k values")


if __name__=="__main__":
    main()
