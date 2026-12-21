"""Build only a Go test overlay. For fixed input AdviseStockMode.Gap is affine in k."""
from pathlib import Path
import os,sys,struct
import numpy as np

HERE=Path(__file__).resolve().parent
BASE=HERE.parent
REF=BASE/"model22_significance"
COST=BASE/"model22_cost_sensitivity"
sys.path.insert(0,str(BASE/"stock_mode_go"))
import backend
WORK=backend.WORK.parent/"model22_k_search"
WORK.mkdir(exist_ok=True,parents=True)
GRID=(1,2,3,5,10,15,20,30,50)
os.environ["NUMBA_CACHE_DIR"]=str(WORK/"jit")
os.environ["GOMAXPROCS"]="2"
os.environ["GOMEMLIMIT"]="96MiB"

DECISION = r'''
    if why != "" || quotaOnly {panic("guard failure")}
    input := StockModeInput{Stock:stock,Mu:mu,Alpha:alpha,Weights:w,
        DelaySecs:stockModeDefaultDelaySecs,Coefficient:50,AutoTransfer:false,PreviousSplit:prev}
    top := AdviseStockMode(input)
    // The same threshold is applied to k*ExpectedOversold - ExpectedLost at
    // every k. Equal endpoint modes imply the same mode throughout the grid.
    input.Coefficient=1
    if top.Mode==StockModeShared && top.ExpectedOversold>=0 {return 0}
    bottom:=AdviseStockMode(input)
    if bottom.Mode==StockModeShared && top.Mode==StockModeShared {return 0}
    q:=top.Quota
    if q[0]<0 || q[1]<0 || q[0]+q[1]!=stock {panic("bad quota")}
    var mask uint32
    if bottom.Mode==top.Mode {
        mask=511
    } else {
        for i,k:=range ks {
            input.Coefficient=k
            if AdviseStockMode(input).Mode==StockModeSplit {mask|=1<<i}
        }
    }
    return (uint32(q[0]+1)<<16)|mask
}
var ks=[]float64{1,2,3,5,10,15,20,30,50}
'''


def build():
    src=(BASE/"stock_mode_go/bridge_test.go").read_text(encoding="utf8")
    prefix=src[:src.index("if why !=")].replace("hmDecision(row []byte) uint16","hmDecision(row []byte) uint32")
    bridge=src[src.index("func TestHMBridge"):src.index("// Compare the direct")]
    bridge=bridge.replace("200000)","400000)").replace("PutUint16(out[i*2:]","PutUint32(out[i*4:]").replace("out[:2*n]","out[:4*n]")
    parity=src[src.index("// Compare the direct"):]
    start=parity.index("mode, why, d :=")
    end=parity.index("if split == 0")
    parity=parity[:start]+r'''
        value:=hmDecision(row[:])
        for i,k:=range ks {
            env:=modeDefaults
            env.coefficient=k
            mode,why,d:=buildStockModeAdvice(in,forecast,env,prev)
            if why!=StockModeReasonRule || d.DelaySeconds!=300 || d.Coefficient!=k {t.Fatal("inputs",j,k)}
            if mode==StockModeSplit {
                split++
                if value & (1<<i)==0 || int64(value>>16)-1!=*d.Channels[0].QuotaIfSplit {t.Fatal("split",j,k)}
            } else if value & (1<<i)!=0 {t.Fatal("shared",j,k)}
        }
    }
    '''+parity[end:].replace("split == 2048","split == 2048*9").replace("matched 2048","matched 18432")
    (WORK/"bridge_test.go").write_text(prefix+DECISION+bridge+parity,encoding="utf8")
    backend.WORK=backend.HERE=WORK
    backend.EXE=WORK/"grid.test.exe"
    backend.build()


class Bridge(backend.Bridge):
    def predict(self,rows):
        n=len(rows)
        if n==0:
            return np.empty(0,np.uint32)
        assert rows.flags.c_contiguous and rows.shape==(n,68) and rows.dtype==np.uint16
        if n>100000:
            return np.concatenate([self.predict(rows[j:j+100000]) for j in range(0,n,100000)])
        self.proc.stdin.write(struct.pack("<I",n))
        self.proc.stdin.write(memoryview(rows).cast("B"))
        self.proc.stdin.flush()
        raw=self.proc.stdout.read(4*n)
        if len(raw)!=4*n:
            raise RuntimeError("Go bridge terminated")
        return np.frombuffer(raw,dtype="<u4")


if __name__=="__main__":
    build()
