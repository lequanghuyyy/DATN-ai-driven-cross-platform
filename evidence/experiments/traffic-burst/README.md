# Experiment run 20261020t172736-3df57688

Scenario: traffic
Status: succeeded
Config hash: cc636ad46c407f83ecdab4676e7c289ba59c5be8a9a380bebe5c46bee27a7329
Input hash: 05a770aa5983b5f6e68e58342fb4ca4a9f2acd028eccd957d5ffc64e213f592d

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
