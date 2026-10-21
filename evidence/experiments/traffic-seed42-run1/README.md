# Experiment run 20261020t172625-3351ae45

Scenario: traffic
Status: succeeded
Config hash: 407e63b99849bff4457508c0d44edc2488461fae88cdd72ea2285ec1d5bb3d4b
Input hash: 09a9b43de85edf1b76dbbf7268d8e14ea8e8d99af3e2abf5591a5691f2eb1d5a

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
