---
schema_version: 1
expected_failure: false
bug: false
source_hash: 9ea1dd99fa5bdca1e9fe00778d8df5c69dfb49c6bd24723a3a726cfadb380745
---

## Expected Events

```ndjson
{"type":"init","message":"session started","timestamp":"0001-01-01T00:00:00Z"}
{"type":"action","message":"text:I'll create `pong.txt` in this directory with the single word `pong`.","timestamp":"0001-01-01T00:00:00Z"}
{"type":"action","message":"tool:write","timestamp":"0001-01-01T00:00:00Z"}
{"type":"action","message":"text:Created `pong.txt` in this directory. Its contents are the single word `pong`.","timestamp":"0001-01-01T00:00:00Z"}
{"type":"result","message":"turn complete","timestamp":"0001-01-01T00:00:00Z","tokens_in":19641,"tokens_out":170}
```

## Expected Error

```json

```
