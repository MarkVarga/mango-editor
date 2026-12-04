# mutate.py — prove a test can fail

Applies one code change ("mutant") at a time, runs the named test, restores the file. A mutant counts as **caught** only when the test run fails with a test failure; a build failure is reported as *not caught* (rewrite the mutant so it compiles).

```
python .claude/tools/mutate/mutate.py <mutants.json> < /dev/null
```

`mutants.json` is a list of:

```json
{"file": "internal/ui/goto.go", "from": "exact text (must occur once)", "to": "replacement", "test": "^TestName$", "pkg": "./internal/ui"}
```

`pkg` defaults to `./internal/ui`. The script `chdir`s to the repository root (and on Windows prepends `C:\Program Files\Go\bin` to PATH if present).

Write the JSON with the Write tool (Go escapes like `\n` inside `from`/`to` must be JSON escapes). A surviving mutant means either the test is weak (fix the test) or the guarded code is redundant (remove it and record the call).
