"""Usage: python mutate.py mutants.json
Each mutant: {"file":..., "from":..., "to":..., "test": regex}. Applies, runs go test, restores.
A mutant is CAUGHT only if the test run FAILS with a test failure (not a build failure)."""
import json, os, subprocess, sys
os.chdir(os.path.abspath(os.path.join(os.path.dirname(__file__), '..', '..', '..')))
env = dict(os.environ)
if os.name == 'nt' and os.path.isdir(r'C:\Program Files\Go\bin'):
    env['PATH'] = r'C:\Program Files\Go\bin;' + env['PATH']
muts = json.load(open(sys.argv[1], encoding='utf-8'))
bad = 0
for m in muts:
    p = m['file']
    orig = open(p, encoding='utf-8').read()
    if orig.count(m['from']) != 1:
        print('SKIP (pattern count %d): %s' % (orig.count(m['from']), m['test'])); bad += 1; continue
    open(p, 'w', encoding='utf-8', newline='').write(orig.replace(m['from'], m['to']))
    try:
        r = subprocess.run(['go', 'test', m.get('pkg', './internal/ui'), '-count=1', '-run', m['test']],
                           capture_output=True, text=True, env=env, timeout=300)
        out = r.stdout + r.stderr
        if 'build failed' in out or '[setup failed]' in out:
            verdict = 'BUILD FAILED (not caught)'; bad += 1
        elif r.returncode != 0:
            verdict = 'caught'
        else:
            verdict = 'SURVIVED'; bad += 1
        print('%-9s %s' % (verdict, m['test']))
        if verdict != 'caught':
            print(out[-800:])
    finally:
        open(p, 'w', encoding='utf-8', newline='').write(orig)
print('problems:', bad)
