"""Check the probability inversions, event semantics, randomization and accounting."""
import json
from scipy.stats import nbinom, poisson
from engine import np, HERE, shared, private, arrivals, channel_quota, MAX_STOCK
from simulate import build_lookup, load_models, SCENARIOS


def event_check():
    times = np.array([1.,3.,10.,16.])
    channels = np.array([0,1,0,1],np.int8)
    accepted = np.zeros(4,np.bool_)
    assert shared(1,2,times,channels,4,accepted)==(1,0,1,0,0)
    assert shared(1,2,times,channels,2,accepted)==(1,0,0,0,0)
    assert private(1,1,2,times,channels[::-1].copy(),4,1)==(1,0,0,1,0)
    assert private(3,1,3,times,channels,10,1)==(1,1,0,1,1)
    assert private(3,1,3,times,channels,9,1)==(2,1,0,0,1)
    assert private(2,1,2,times,np.zeros(4,np.int8),0,1)==(1,0,0,1,0)
    assert private(2,1,2,times,np.zeros(4,np.int8),0,0)==(2,0,0,0,1)
    rng = np.random.default_rng(20261213)
    for _ in range(1000):
        n = int(rng.integers(1,80))
        ones = int(rng.integers(0,n+1))
        s = int(rng.integers(1,60))
        lag = int(rng.choice([0,60,300,1800,43200]))
        times = np.empty(n)
        channels = np.empty(n,np.int8)
        accepted = np.zeros(n,np.bool_)
        arrivals(n,ones,times,channels)
        assert np.all(np.diff(times)>=0) and 0<=times[0]<=times[-1]<43200
        assert (channels==0).sum()==ones
        # Independent oracle for shared mode. Count reservations directly at each arrival.
        sales = []
        for t,c in zip(times,channels):
            if sum(j==c or u+lag<=t for u,j in sales)<s:
                sales.append((t,c))
        f0 = sum(c==0 for _,c in sales[:s])
        ref = (f0,min(s,n)-f0,max(0,len(sales)-s),0,0)
        assert shared(s,n,times,channels,lag,accepted)==ref
        q = int(rng.integers(0,s+1))
        keep = int(rng.integers(0,2))
        # Independent ledger of individual quota units, each with its own availability time.
        tickets = [[0.]*q,[0.]*(s-q)]
        lost,moved = 0,0
        orders = [0,0]
        for t,c in zip(times,channels):
            if not any(tickets):
                break
            if not tickets[c] or tickets[c][0]>t:
                lost += 1
                continue
            tickets[c].pop(0)
            orders[c] += 1
            if not tickets[c] and len(tickets[1-c])>keep and tickets[1-c][-1]<=t:
                tickets[1-c].pop()
                tickets[c].append(t+lag)
                moved += 1
        assert private(s,q,n,times,channels,lag,keep)==(*orders,0,lost,moved)


def check_probabilities():
    vintages,_ = load_models()
    params, limits = build_lookup(vintages)
    stock = np.arange(1,MAX_STOCK+1)
    worst = 0.
    for j, alpha in enumerate([0.]+[m["nb2"]["dispersion"] for m in vintages]):
        for k, p in enumerate((.01,.10)):
            mu = limits[j,k,1:]
            sf = poisson.sf(stock-1,mu) if j==0 else nbinom.sf(stock-1,1/alpha,1/(1+alpha*mu))
            worst = max(worst,float(np.max(abs(sf-p))))
    assert worst < 1e-9
    return worst


def check_results():
    data = json.loads((HERE/"replay.json").read_text())
    paired = json.loads((HERE/"paired.json").read_text())
    assert set(data)==set(SCENARIOS)
    for key, case in data.items():
        periods = case["periods"]
        totals = periods["all"]
        for method,row in totals.items():
            assert row["requested"]==31788324
            assert row["fulfilled"]+row["oversold"]+row["blocked_with_stock"]+row["rejected_empty"]==31788324
            assert row["gap_to_pooled_fulfilled"]>=0
            assert row["private_days"]<=row["in_stock_days"]
            assert row["to_private"]>=row["to_shared"]
            assert row["to_private"]-row["to_shared"]<=104547
            if key=="instant":
                assert row["oversold"]==0
        for method in ("mean7","poisson","nb2"):
            assert periods["cold"][method]==periods["cold"]["shared"]
        if case["cover_days"]==3:
            assert totals["shared"]["fulfilled"]==data["base"]["periods"]["all"]["shared"]["fulfilled"]
    assert data["base"]["periods"]["all"]["shared"]==data["move_last"]["periods"]["all"]["shared"]
    for matched, other in [("matched","base"),("matched_move_last","move_last")]:
        for method in ("mean7","poisson","nb2","shared"):
            assert data[matched]["periods"]["all"][method]==data[other]["periods"]["all"][method]
        for method in ("private","fixed"):
            assert data[matched]["periods"]["cold"][method]==data["base"]["periods"]["cold"]["shared"]
    for window in ("all","eligible","last224"):
        assert paired[window]["requests"]==data["base"]["periods"][window]["shared"]["requested"]
    return len(data)


if __name__=="__main__":
    event_check()
    error = check_probabilities()
    validated = check_results()
    report = dict(random_event_checks=1000, max_threshold_error=error, scenarios=validated,
                  requests_per_scenario=31788324)
    (HERE/"checks.json").write_text(json.dumps(report,indent=2)+"\n")
    print(report)

