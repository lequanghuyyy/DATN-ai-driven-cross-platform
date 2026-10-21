# Experiment run 20261020t172607-d3500fe1

Scenario: a-to-b
Status: succeeded
Config hash: 276eb19566143e1a0c3d6d6167736f1d40789b88d6e671f4c3d22f5f10fae993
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
