"""Walk-forward Poisson and NB2 fits for each H&M sales channel."""
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent))
from design import CACHE, OUT, COLUMNS, np
from download import digest
from train import fit_fold, PENALTIES
from threadpoolctl import threadpool_limits


def load_data():
    manifest = json.loads((OUT/"simulation/earlier_models.json").read_text())
    for fname, key in [("q","matrix_sha256"),("channel1","channel1_sha256")]:
        if digest(CACHE/(fname+".npy")) != manifest[key]:
            raise ValueError("Unexpected input: " + fname)
    return (np.load(CACHE/"q.npy",mmap_mode="r"),np.load(CACHE/"channel1.npy",mmap_mode="r"),
            np.load(CACHE/"meta.npz"))


def fit_all():
    q,c1,meta = load_data()
    c2 = np.lib.format.open_memmap(CACHE/"channel2.npy",mode="w+",dtype=np.uint16,shape=q.shape)
    for start in range(0,len(q),2048):
        sl = slice(start,start+2048)
        assert (c1[sl]<=q[sl]).all()
        np.subtract(q[sl],c1[sl],out=c2[sl])
    c2.flush()
    del c2
    c2 = np.load(CACHE/"channel2.npy",mmap_mode="r")
    assert c1.sum()==9408462 and c2.sum()==22379862
    path = HERE/"channel_models.json"
    result = dict(columns=COLUMNS,penalties=PENALTIES,history_start="first article sale on either channel",
                  channel1_sha256=digest(CACHE/"channel1.npy"),channel2_sha256=digest(CACHE/"channel2.npy"),
                  channels={"1":[],"2":[]})
    if "--resume" in sys.argv and path.exists():
        old = json.loads(path.read_text())
        for key in ("columns","history_start","channel1_sha256","channel2_sha256"):
            assert old[key]==result[key]
        result["channels"] = old["channels"]
    # Expanding training, 28 validation days, disjoint 56-day forecasts from day index 62.
    for fold in range(11,-1,-1):
        for name, panel in [("1",c1),("2",c2)]:
            channel = result["channels"][name]
            if any(f["fold"]==fold for f in channel):
                continue
            print("Channel",name,"fold",fold,flush=True)
            model = fit_fold(panel,meta["first"],fold)
            channel.append(model)
            path.write_text(json.dumps(result,indent=2,allow_nan=False)+"\n")
    print("Both channels completed.",flush=True)


if __name__=="__main__":
    with threadpool_limits(limits=1,user_api="blas"):
        fit_all()
