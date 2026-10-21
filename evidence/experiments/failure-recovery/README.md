# Experiment run 20261020t172757-3f1c36e7

Scenario: failure-recovery
Status: succeeded
Config hash: a72f24662540f5fbeaec804443b31265c5061c7aa86da0c5ddea83ebb0febc45
Input hash: 1b2c8014d3957d8c26d5cbc856d176df709fc5a97d9c92c43aa4bc243d0946e4

## Files

- config.json - the parameters this run was asked to use
- manifest.json - run identity, commit, database version, and the two hashes that make the run reproducible
- input.jsonl - the exact order events, in send order, that the workload attempted
- orders.jsonl - one row per order with BOTH decisions: what the simulated channel did and what the Core did
- polling-attempts.jsonl - inventory_poll_attempts copied out of the schema, the raw polling audit
- inventory-snapshots.jsonl - sampled Core balances over the run
- channel-state.jsonl - sampled channel published/accepted/available quantities
- summary.json - the derived numbers the report cites, plus the oversell status
- run.log - the runner's own structured log

## Reproducing

The input hash covers the event payloads and nothing about where the run was written, so a
second run with the same scenario, seed and weights must print the same input hash. The
manifest records the commit SHA so it is clear which code produced the numbers.

Nothing in this directory was produced by talking to a marketplace. Every channel row is
environment = 'simulated'.
