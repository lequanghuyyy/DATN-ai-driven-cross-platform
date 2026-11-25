package allocsim

import "testing"

func poolCellOf(scenario string, volume float64, latency string) PoolCell {
	for _, c := range PoolCells() {
		if c.Scenario.Name == scenario && c.Volume == volume && c.Latency.Name == latency {
			return c
		}
	}
	panic("no such pool cell")
}

func TestPoolRunsConserveUnitsAndCustomers(t *testing.T) {
	params := DefaultParams()
	for _, cell := range []PoolCell{poolCellOf("skewed_live", 600, "slow_one"), poolCellOf("balanced", 60, "fast"), poolCellOf("skewed", 6000, "medium")} {
		for _, policy := range PoliciesThree {
			for _, seed := range []int64{1, 2} {
				r := SimulatePool(cell, policy, params, seed)
				if r.Sold+r.Idle != cell.StockUnits {
					t.Fatalf("%v/%v %s: sold %d + idle %d != stock %d", cell.Scenario.Name, cell.Volume, policy, r.Sold, r.Idle, cell.StockUnits)
				}
				if r.Demand != r.Sold+r.Oversold+r.LostWithStock+r.LostNoStock {
					t.Fatalf("customers vanished: %+v", r)
				}
			}
		}
	}
}

func TestPoolArmsFaceTheSameCustomersAndAreDeterministic(t *testing.T) {
	params := DefaultParams()
	cell := poolCellOf("skewed", 600, "medium")
	want := SimulatePool(cell, PoolOpen, params, 3).Demand
	for _, policy := range PoliciesThree {
		if got := SimulatePool(cell, policy, params, 3).Demand; got != want {
			t.Fatalf("%s faced %d customers, pool faced %d: not paired", policy, got, want)
		}
	}
	if SimulatePool(cell, PoolAICap, params, 3) != SimulatePool(cell, PoolAICap, params, 3) {
		t.Fatal("same seed, different result")
	}
}

func TestAnInstantlyUpdatedPoolNeverOversells(t *testing.T) {
	// Not a hypothesis of the protocol: a mechanical check that the stale-view mechanism is the only source of overselling.
	params := DefaultParams()
	cell := poolCellOf("skewed", 6000, "fast")
	cell.Latency = Latency{Name: "instant", P95Seconds: [3]float64{0, 0, 0}}
	for seed := int64(1); seed <= 3; seed++ {
		if r := SimulatePool(cell, PoolOpen, params, seed); r.Oversold != 0 {
			t.Fatalf("with no delay nothing can be oversold, got %+v", r)
		}
	}
}

func TestPartitionNeverOversellsAtThisScale(t *testing.T) {
	params := DefaultParams()
	cell := poolCellOf("balanced", 60, "slow_one")
	for seed := int64(1); seed <= 3; seed++ {
		if r := SimulatePool(cell, Partition, params, seed); r.Oversold != 0 {
			t.Fatalf("partition oversold: %+v", r)
		}
	}
}

func TestPoolGridIsTheOneInTheProtocol(t *testing.T) {
	if n := len(PoolCells()); n != 27 {
		t.Fatalf("cells = %d, protocol says 3 x 3 x 3 = 27", n)
	}
	for _, c := range PoolCells() {
		if want := int(0.95 * 14 * c.Volume); c.StockUnits < want-1 || c.StockUnits > want+1 {
			t.Fatalf("stock %d for volume %v, protocol says 0.95 x 14 x volume", c.StockUnits, c.Volume)
		}
	}
}
