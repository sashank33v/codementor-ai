"""Fixed-code, bounded VM-local benchmark. Not a production capacity test."""
import concurrent.futures
import json
import math
import time
from lifecycle import Worker

CASES = {'python': 'print(42)', 'javascript': 'console.log(42)',
         'go': 'package main\nimport "fmt"\nfunc main(){fmt.Println(42)}'}

def percentile(rows, p):
    return sorted(rows)[math.ceil(len(rows) * p) - 1]

def main():
    w = Worker(); w.ready()
    def empty():
        return not w.docker('ps','-aq','--filter','label=codementor.executor=v2').strip()
    if not empty(): raise RuntimeError('Existing v2 jobs: refusing benchmark')
    report = {}
    for lang, code in CASES.items():
        count, concurrency = (2, 1) if lang == 'go' else (8, 2)
        def job(_):
            start = time.monotonic()
            result = w.execute(lang, code, '', 5000, 256)
            stage = result.get('run', result.get('compile'))
            if stage['status'] != 'OK' or stage['stdout'].strip() != '42':
                raise RuntimeError(f'{lang} benchmark job failed: {stage["status"]}')
            return round((time.monotonic()-start)*1000,2)
        with concurrent.futures.ThreadPoolExecutor(max_workers=concurrency) as pool:
            values = list(pool.map(job, range(count)))
        if not empty(): raise RuntimeError('Job cleanup not verified')
        report[lang] = {'requests':count,'concurrency':concurrency,'failures':0,
                        'p50_ms':percentile(values,.5),'p95_ms':percentile(values,.95),'max_ms':max(values)}
        print(json.dumps({lang:report[lang]}), flush=True)
    print('BENCHMARK PASSED: bounded VM-local jobs; Go includes cold compilation', flush=True)
if __name__ == '__main__': main()
