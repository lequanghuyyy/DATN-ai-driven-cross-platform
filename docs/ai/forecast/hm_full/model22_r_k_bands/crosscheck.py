from pathlib import Path
import csv
from fractions import Fraction as F
base_dir=Path(__file__).resolve().parent.parent
root=base_dir/'model22_r_k_bands'
exp=base_dir/'model22_r_k_sensitivity'
base=base_dir/'model22_k_search'
def read(path):
    with path.open(encoding='utf-8-sig') as f: return list(csv.DictReader(f))
def key(x): return x['window'],int(x['block']),x.get('scheme',x.get('rule')),float(x['r'])
ix={key(x):x for x in read(root/'grid_check.csv')}
tests=read(exp/'tests.csv')
assert len(ix)==len(tests)==216
for test in tests:
    ref=ix[key(test)]
    assert test['k_mean7']==ref['k_mean7'] and test['k_lgb22']==ref['k_lgb']
    for a,b in [('delta','delta'),('p','p_raw'),('holm','p_holm')]:
        assert abs(float(test[a])-float(ref[b]))<1e-12
print('All 216 tests agree incl k pair, score, raw p and Holm')
pp=read(base/'periods.csv')
opp={(row['period'],row['method'],int(row['k'])): (int(row['oversold']),int(row['gap_to_shared'])) for row in pp}
for conf in read(exp/'grid.csv'):
    for m in ('mean7','poisson22','nb22','lgb22'):
        r=F(conf['r']) if conf['scheme']=='B' else F(3)
        def rank(k):
            a,b=opp['early',m,k]
            return a*r+b,k!=3,k
        k=min([1,2,3,5,10,15,20,30,50],key=rank)
        a,b=opp[conf['window'],m,k]
        assert int(conf['k_'+m])==k and F(conf['score_'+m])==a*F(conf['r'])+b
print('All grid scores and k values agree')
alld=read(base_dir/'model22_significance/daily_stock.csv')
priv=[row for row in alld if row['policy']=='private']
assert len(priv)==1468
val=sum(int(row['gap_to_shared']) for row in priv)
assert sum(int(row['oversold']) for row in priv)==0
print('full all split control',val,'vs LGB at k50 crosses at',(val-9679)/3216)
print(6881/827,287/186,810/581)
