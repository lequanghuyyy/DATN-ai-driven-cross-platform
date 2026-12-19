"""Prepare observed channel counts, and extend the four existing 56-day model vintages."""
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
from design import CACHE, OUT, np
from download import digest
from train import fit_fold
from threadpoolctl import threadpool_limits


def split_channels(q, ids):
    sys.path.insert(0, str(CACHE / "lib"))
    import duckdb
    db = duckdb.connect(config={"threads": 2, "memory_limit": "128MB"})
    c = np.lib.format.open_memmap(CACHE/"channel1.npy",mode="w+",dtype=np.uint16,shape=q.shape)
    c[:] = 0
    for info in json.loads((OUT/"source.json").read_text())["files"]:
        if not info["name"].startswith("transactions/"):
            continue
        path = CACHE / info["name"]
        assert digest(path) == info["sha256"]
        cursor = db.execute("""SELECT (CAST(t_dat AS DATE) - DATE '2018-09-20') AS d,
                            article_id FROM read_parquet(?) WHERE sales_channel_id=1""", [str(path)])
        while True:
            batch = cursor.fetch_df_chunk(64)
            if not len(batch):
                break
            i = np.searchsorted(ids,batch.article_id.values)
            assert np.all(ids[i] == batch.article_id.values)
            np.add.at(c, (i, batch.d.values), 1)
    db.close()
    c.flush()
    assert all((c[j:j+1000] <= q[j:j+1000]).all() for j in range(0,len(q),1000))
    assert c.sum()==9408462 and q.sum()-c.sum()==22379862
    print("Observed channel units",c.sum(),q.sum()-c.sum(),flush=True)


def prepare():
    models = json.loads((OUT/"models.json").read_text())
    assert digest(CACHE/"q.npy") == models["matrix_sha256"]
    q = np.load(CACHE/"q.npy", mmap_mode="r")
    meta = np.load(CACHE/"meta.npz")
    split_channels(q,meta["ids"])
    previous = HERE/"earlier_models.json"
    extended = dict(matrix_sha256=models["matrix_sha256"], channel1_sha256=digest(CACHE/"channel1.npy"),
                    folds=[])
    for fold in range(4,12):
        extended["folds"].append(fit_fold(q,meta["first"],fold))
        previous.write_text(json.dumps(extended,indent=2,allow_nan=False)+"\n")


if __name__ == "__main__":
    with threadpool_limits(limits=1,user_api="blas"):
        prepare()
