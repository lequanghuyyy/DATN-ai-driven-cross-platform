"""Train-only sampling, rolling forecast audit, isolated from OctoFlow application data."""
import os
for name in ('OPENBLAS_NUM_THREADS','MKL_NUM_THREADS','OMP_NUM_THREADS'):
    os.environ[name]='1'
import hashlib,json,zipfile
from pathlib import Path
import numpy as np
import pandas as pd
from sklearn.linear_model import PoissonRegressor

def load_m5():
    z=zipfile.ZipFile('m5.zip')
    assert hashlib.file_digest(open('m5.zip','rb'),'sha256').hexdigest()=='cc704ba15d6802f8262e6ec7d4c6041e4ad6366a94365e8c84f721e450eed774'
    cols=['item_id','store_id']+['d_'+str(i) for i in range(1465,1942)]
    parts=[]
    for x in pd.read_csv(z.open('sales_train_evaluation.csv'),usecols=cols,chunksize=1500):
        parts.append(x[x.store_id.str.startswith('CA_')])
    frame=pd.concat(parts).sort_values(['item_id','store_id'])
    ids=frame.item_id.unique()
    assert np.array_equal(frame.store_id.to_numpy(),np.tile(['CA_1','CA_2','CA_3','CA_4'],len(ids)))
    arr=frame[cols[2:]].to_numpy().reshape(len(ids),4,-1).transpose(0,2,1)
    rate=arr[:,-140:-84,:].sum(axis=2).mean(axis=1)
    rng=np.random.default_rng(20261212)
    take=[]; tiers=[]
    for cat in ['FOODS','HOUSEHOLD','HOBBIES']:
        for tier,low,high in [('sparse',0,.5),('mid',.5,2),('fast',2,15)]:
            eligible=np.flatnonzero((rate>low)&(rate<=high)&np.char.startswith(ids.astype(str),cat))
            take.extend(rng.choice(eligible,20,replace=False))
            tiers.extend([tier]*20)
    dates=pd.to_datetime(pd.read_csv(z.open('calendar.csv')).date.iloc[1464:1941])
    assert len(set(take))==180 and str(dates.iloc[-56].date())=='2016-03-28'
    return arr[take],ids[take].astype(str),np.array(tiers),dates
def design(y,week):
    lags=np.lib.stride_tricks.sliding_window_view(y[:,:-1],28,axis=1)
    last=lags[:,:,-7:]
    return np.concatenate((np.log1p(np.stack((lags[:,:,-1],lags[:,:,-7],last.mean(axis=2),lags.mean(axis=2)),axis=2)),
             (last>0).mean(axis=2,keepdims=True),np.broadcast_to(np.eye(7)[week[28:]],(*last.shape[:2],7))),axis=2)
def fit(y,dates,tiers,ntest,name):
    y=y[:,-(365+28+28+ntest):]
    week=dates.dt.weekday.to_numpy()[-y.shape[1]:]
    x=design(y,week)
    labels=y[:,28:]
    assert x.shape==(len(y),365+28+ntest,12)
    train=x[:,:365].reshape(-1,12)
    valid=x[:,365:393].reshape(-1,12)
    actual=labels[:,365:393].ravel()
    options=[]
    for alpha in (.0001,.001,.01,.1,1.0):
        fit_model=PoissonRegressor(alpha=alpha,max_iter=500,tol=1e-9).fit(train,labels[:,:365].ravel())
        options.append((np.mean(abs(fit_model.predict(valid)-actual)),alpha,fit_model))
    _,alpha,model=min(options)
    coef=np.r_[model.intercept_,model.coef_]
    targets=labels[:,-ntest:]
    pred=model.predict(x[:,-ntest:].reshape(-1,12)).reshape(targets.shape)
    mean7=(np.lib.stride_tricks.sliding_window_view(y[:,:-1],7,axis=1)[:,-ntest:].sum(axis=2)+.5)/7
    result=dict(alpha=alpha,coefficients=coef.tolist(),val_mae={str(a):v for v,a,_ in options},train_end=str(dates.iloc[-ntest-29].date()),test_start=str(dates.iloc[-ntest].date()),test_end=str(dates.iloc[-1].date()),scores={})
    for t in ['all']+sorted(set(tiers)):
        keep=tiers==t if t!='all' else np.ones(len(tiers),bool)
        a=targets[keep]
        for method,p in [('Mean7',mean7),('Poisson',pred)]:
            e=p[keep]-a
            result['scores'].setdefault(t,{})[method]=dict(mae=float(np.mean(abs(e))),wape=float(abs(e).sum()/a.sum()),bias=float(e.mean()),n=int(e.size))
    np.savez_compressed(name+'_prediction.npz',actual=targets,mean7=mean7,ml=pred,tiers=tiers)
    Path(name+'_forecast.json').write_text(json.dumps(result,indent=2))
    print(name,alpha,result['scores'],flush=True)
    return coef
if __name__=='__main__':
    raw,ids,tiers,dates=load_m5()
    coef=fit(raw.sum(axis=2),dates,tiers,56,'m5')
    np.savez_compressed('m5_panel.npz',demand=raw[:,-56:],ids=ids,tiers=tiers,coef=coef,valid=raw[:,-84:-56],prev=raw[:,-112:-84],week=dates.dt.weekday.to_numpy()[-56:])
    hmfile=Path(__file__).resolve().parents[3] / 'hm-demo' / 'daily_units.csv'
    hmdata=pd.read_csv(hmfile,parse_dates=['date']).pivot(index='date',columns='sku',values='qty').asfreq('D').fillna(0)
    h=hmdata.to_numpy().T
    r=h[:,-168:-112].mean(axis=1)
    tiers=np.select([r==0,r<=.5,r<=2],['no_recent_sales','sparse','mid'],default='fast')
    fit(h,hmdata.index.to_series(),tiers,84,'hm')
    print('HM sha256',hashlib.file_digest(hmfile.open('rb'),'sha256').hexdigest())
