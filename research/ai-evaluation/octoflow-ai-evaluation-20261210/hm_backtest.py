"""Backtest 24h aggregate sales, with days defined by the dates in the H&M file."""
import json
import sys
from pathlib import Path
import numpy as np
import pandas as pd
from sklearn.linear_model import PoissonRegressor
from scipy.stats import poisson, nbinom

out = Path(__file__).resolve().parent
root = Path(sys.argv[1]).resolve() if len(sys.argv)>1 else Path.cwd()
file = root / "research/hm-demo/daily_units.csv"
orders = pd.read_csv(file, parse_dates=["date"])
panel = orders.pivot_table(index="date",columns="sku",values="qty",aggfunc="sum")
panel = panel.reindex(pd.date_range(panel.index.min(),panel.index.max())).fillna(0)
Y = panel.values
T, N = Y.shape
cs = np.vstack([np.zeros(N),np.cumsum(Y,axis=0)])
first = np.argmax(Y>0,axis=0)
allx, ally, times, means, naive = [], [], [], [], []
for t in range(56,T):
    active = t-first>=56
    if not active.any(): continue
    avg = [(cs[t]-cs[t-w])/w for w in (7,28,56)]
    week = np.broadcast_to(np.eye(7)[panel.index[t].dayofweek], (N,7))
    x = np.column_stack([np.log1p(a) for a in avg]+[week])
    allx.extend(x[active]); ally.extend(Y[t,active]); times.extend([t]*sum(active))
    means.extend(avg[0][active]+0.5/7); naive.extend(Y[t-7,active])
x,y,t,mean7,prevweek=map(np.asarray,(allx,ally,times,means,naive))
train,cal,test=t<T-140,(t>=T-140)&(t<T-84),t>=T-84
model = PoissonRegressor(alpha=.001, max_iter=200).fit(x[train],y[train])
m = np.maximum(model.predict(x),1e-8)
# NB2 method of moments on the 56-day calibration window, shared conditional mean.
alpha = max(1e-6,float(np.sum((y[cal]-m[cal])**2-y[cal])/np.sum(m[cal]**2)))
z=y[test]
def scores(mu,dist=None):
    s={"wape":float(np.abs(z-mu).sum()/z.sum()), "bias":float((mu.sum()-z.sum())/z.sum())}
    if dist is not None:
        lo,hi=dist.ppf(.1),dist.ppf(.9)
        s.update(neg_log_score=float(-dist.logpmf(z).mean()),coverage_80=float(((z>=lo)&(z<=hi)).mean()), mean_width_80=float((hi-lo).mean()))
    return s
res={"source":"H&M, date-level sales with missing calendar dates zero-filled after first sale; stockouts unknown",
     "test_start":str(panel.index[T-84].date()),"test_end":str(panel.index[-1].date()),"test_days":84,"train_n":int(train.sum()),"calibration_n":int(cal.sum()),"test_n":int(test.sum()),"test_skus":int((T-84-first>=56).sum()),"test_units":int(z.sum()),"test_zero_fraction":float((z==0).mean()),"nb2_alpha":alpha,
     "same_weekday_last_week":scores(prevweek[test]), "mean7_half_unit_prior":scores(mean7[test],poisson(mean7[test])),
     "pooled_poisson":scores(m[test],poisson(m[test])), "nb2_shared_mean":scores(m[test],nbinom(1/alpha,1/(1+alpha*m[test])))}
(out/"hm_backtest.json").write_text(json.dumps(res,indent=2)+"\n", encoding="utf-8")
print(json.dumps(res,indent=2))
