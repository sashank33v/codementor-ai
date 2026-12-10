"""Trusted local integration checks. Creates and deletes only generated test users."""
import argparse
import json
import re
import secrets
import subprocess
import time
import urllib.request
import urllib.error
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BASE = "http://127.0.0.1:8080/api/v1"
VM = "codementor-executor"
USERS = []
UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))

def require(condition, message):
    if not condition:
        raise RuntimeError(message)

def api(method,path,body=None,token=None):
    headers = {"Content-Type":"application/json"}
    if token: headers["Authorization"]="Bearer "+token
    req=urllib.request.Request(BASE+path,data=None if body is None else json.dumps(body).encode(),headers=headers,method=method)
    try:
        with OPENER.open(req,timeout=145) as r:
            raw=r.read();return r.status,json.loads(raw) if raw else {}
    except urllib.error.HTTPError as e:
        raw=e.read();return e.code,json.loads(raw) if raw else {}

def expect(method,path,status,body=None,token=None):
    got,result=api(method,path,body,token)
    require(got==status,f"{method} {path}: expected {status}, got {got}")
    return result

def sql(statement):
    result=subprocess.run(["docker","compose","--project-directory",str(ROOT/"infrastructure"),"-f",str(ROOT/"infrastructure/compose.yaml"),"exec","-T","postgres","psql","-X","-Atq","-U","codementor","-d","codementor_ai","-v","ON_ERROR_STOP=1"],input=statement,text=True,stdout=subprocess.PIPE,check=True,timeout=20)
    return result.stdout.strip()

def user():
    email=f"f3-test-{secrets.token_hex(12)}@example.com"
    password=secrets.token_urlsafe(24)
    registered=expect("POST","/auth/register",201,{"display_name":"F3 Integration Test","email":email,"password":password})
    uid=registered["user"]["id"]
    require(UUID.fullmatch(uid),"invalid generated user ID")
    USERS.append(uid)
    login=expect("POST","/auth/login",200,{"email":email,"password":password})
    return uid,login["access_token"]

def fixture(uid,mode="guided",limits=256):
    require(UUID.fullmatch(uid) and uid in USERS and mode in ("guided","strict") and limits in (256,1024),"unsafe fixture")
    fingerprint=secrets.token_hex(32)
    session=sql(f"""
BEGIN;
WITH q AS (
  INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at)
  SELECT '{uid}'::uuid,id,'F3 test','addition','easy','Controlled fixture','integration-test','{fingerprint}','validated',NOW() FROM programming_languages WHERE slug='python'
  RETURNING id
), cases AS (
  INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb)
  SELECT q.id,v.n,v.input,v.expected,v.hidden,2000,{limits} FROM q CROSS JOIN (VALUES (1,'20 22','42',FALSE),(2,'100 23','123',TRUE)) v(n,input,expected,hidden)
), ref AS (
  INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at)
  SELECT id,'print(sum(map(int,input().split())))',TRUE,NOW() FROM q
)
INSERT INTO practice_sessions(user_id,question_id,mode,expires_at)
SELECT '{uid}'::uuid,id,'{mode}',NOW()+INTERVAL '30 minutes' FROM q RETURNING id;
COMMIT;
""")
    require(UUID.fullmatch(session),"invalid fixture session")
    return session

def run(token,language,source,stdin=""):
    return expect("POST","/execution/run",200,{"language":language,"source_code":source,"stdin":stdin},token)

def service(action):
    subprocess.run(["multipass","exec",VM,"--","sudo","systemctl",action,"codementor-gateway.service"],check=True,timeout=30)

def main(outage):
    require(sql("SELECT current_database();")=="codementor_ai","wrong database")
    expect("GET","/ready",200)
    uid,a=user();other,b=user();third,c=user()
    expect("GET","/execution/ready",401)
    expect("POST","/execution/run",401,{"language":"python","source_code":"print(42)"})
    expect("GET","/execution/ready",200,token=a)
    print("PASS: Protected gateway readiness and authentication",flush=True)
    programs={"python":"print(sum(map(int,input().split())))","go":'package main\nimport "fmt"\nfunc main(){var a,b int;fmt.Scan(&a,&b);fmt.Println(a+b)}',"javascript":'const fs=require("fs");console.log(fs.readFileSync(0,"utf8").trim().split(/\\s+/).map(Number).reduce((a,b)=>a+b,0))'}
    for lang,code in programs.items():
        result=run(a,lang,code,"20 22\n")
        require(result["verdict"]=="success" and result["stdout"].strip()=="42",f"{lang} failed")
        print(f"PASS: {lang} end-to-end execution",flush=True)
    result=run(a,"python","raise ValueError('controlled')")
    require(result["verdict"]=="runtime_error","runtime error classification")
    result=run(a,"python","import time; time.sleep(7)")
    require(result["verdict"]=="time_limit_exceeded","timeout classification")
    expect("POST","/execution/run",400,{"language":"bash","source_code":"echo 42"},a)
    expect("POST","/execution/run",400,{"language":"python","source_code":"print(42)","run_memory_limit":-1},a)
    bad_go=run(c,"go","package main\nfunc main() { var = }")
    require(bad_go["verdict"] in ("compilation_error","runtime_error"),"invalid Go syntax accepted")
    print("PASS: Failure classification and request allowlist",flush=True)
    session=fixture(uid)
    expect("POST","/execution/submissions",404,{"session_id":session,"source_code":programs["python"]},b)
    result=expect("POST","/execution/submissions",201,{"session_id":session,"source_code":programs["python"]},a)
    require(result["verdict"]=="accepted" and result["passed"]==2 and result["total"]==2,"accepted verdict mismatch")
    sid=result["id"];require(UUID.fullmatch(sid),"invalid submission ID")
    saved=expect("GET","/execution/submissions/"+sid,200,token=a)
    require(saved==result,"stored submission mismatch")
    expect("GET","/execution/submissions/"+sid,404,token=b)
    require(expect("GET","/execution/sessions/"+session+"/submission",200,token=a)==saved,"session lookup mismatch")
    expect("GET","/execution/sessions/"+session+"/submission",404,token=b)
    hidden=sql(f"SELECT count(*) FROM submission_test_results r JOIN question_test_cases t ON t.id=r.test_case_id WHERE r.submission_id='{sid}'::uuid AND t.is_hidden AND r.actual_output IS NULL;")
    require(hidden=="1" and "cases" not in result and "expected_output" not in result,"hidden result exposure")
    expect("POST","/execution/submissions",404,{"session_id":session,"source_code":programs["python"]},a)
    print("PASS: Atomic submission, ownership, no hidden output, duplicate rejection",flush=True)
    wrong=fixture(other)
    result=expect("POST","/execution/submissions",201,{"session_id":wrong,"source_code":"print(42)"},b)
    require(result["verdict"]=="wrong_answer" and result["passed"]==1,"wrong-answer classification")
    bad=fixture(other,limits=1024)
    expect("POST","/execution/submissions",400,{"session_id":bad,"source_code":programs["python"]},b)
    require(sql(f"SELECT status FROM practice_sessions WHERE id='{bad}'::uuid;")=="active","invalid test changed session")
    strict=fixture(other,mode="strict")
    expect("POST","/execution/run",409,{"language":"python","source_code":"print(42)"},b)
    expect("POST","/execution/submissions",404,{"session_id":strict,"source_code":"print(42)"},b)
    print("PASS: Wrong answer, invalid limits, strict-mode guard",flush=True)
    if outage:
        pending=fixture(third)
        try:
            service("stop")
            expect("GET","/execution/ready",503,token=c)
            expect("POST","/execution/submissions",503,{"session_id":pending,"source_code":programs["python"]},c)
            require(sql(f"SELECT status FROM practice_sessions WHERE id='{pending}'::uuid;")=="active","outage consumed session")
            expect("GET","/ready",200)
        finally:
            service("start")
        for _ in range(15):
            # Poll service via systemctl rather than consume user API quota.
            probe=subprocess.run(["multipass","exec",VM,"--","sudo","systemctl","is-active","--quiet","codementor-gateway.service"])
            if probe.returncode==0:break
            time.sleep(1)
        time.sleep(2)
        expect("GET","/execution/ready",200,token=c)
        result=expect("POST","/execution/submissions",201,{"session_id":pending,"source_code":programs["python"]},c)
        require(result["verdict"]=="accepted","recovery failed")
        print("PASS: Gateway outage, main backend unaffected, recovery and retry",flush=True)
    else:
        print("SKIP: Controlled outage (use --outage for C038)",flush=True)
    print("ALL F3 LIVE CHECKS PASSED",flush=True)

if __name__=="__main__":
    parser=argparse.ArgumentParser();parser.add_argument("--outage",action="store_true");args=parser.parse_args()
    try: main(args.outage)
    finally:
        if USERS:
            require(all(UUID.fullmatch(u) for u in USERS),"unsafe cleanup")
            ids=",".join("'"+u+"'::uuid" for u in USERS)
            sql(f"DELETE FROM users WHERE id IN ({ids});")
            print("PASS: Generated test accounts cleaned up",flush=True)
