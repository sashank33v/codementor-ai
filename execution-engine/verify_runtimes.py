import json
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parent
RUNTIMES = json.loads(
    (ROOT / "runtimes.lock.json").read_text()
)

VM = "codementor-executor"
URL = "http://127.0.0.1:2000/api/v2/execute"

TESTS = {
    "python": {
        "file": "main.py",
        "code": "a, b = map(int, input().split())\nprint(a + b)\n",
    },

    "go": {
        "file": "main.go",
        "code": """
package main

import "fmt"

func main() {
    var a, b int
    fmt.Scan(&a, &b)
    fmt.Println(a + b)
}
""",
    },

    "javascript": {
        "file": "main.js",
        "code": """
const fs = require("fs");

const [a, b] = fs.readFileSync(0, "utf8")
    .trim()
    .split(/\\s+/)
    .map(Number);

console.log(a + b);
""",
    },
}

passed = 0

for language, test in TESTS.items():

    runtime = RUNTIMES[language]

    payload = {
        "language": runtime["runtime"],
        "version": runtime["version"],
        "files": [{
            "name": test["file"],
            "content": test["code"],
        }],
        "stdin": "20 22\n",
    }

    result = subprocess.run([
        "multipass", "exec", VM, "--",
        "curl", "-fsS",
        "--max-time", "90",
        "-X", "POST",
        URL,
        "-H", "Content-Type: application/json",
        "-d", json.dumps(payload),
    ], check=True, capture_output=True, text=True, timeout=100)

    response = json.loads(result.stdout)

    compile_result = response.get("compile")

    if compile_result and compile_result.get("code") != 0:
        raise RuntimeError(
            f"{language} compilation failed:\n{compile_result}"
        )

    run = response["run"]

    assert run["code"] == 0, response
    assert run.get("signal") is None, response
    assert run["stdout"].strip() == "42", response
    assert not run["stderr"].strip(), response

    passed += 1

    print(f"\nPASS: {language}")
    print("Runtime:", runtime["version"])
    print("Expected output: 42")
    print("Actual output:", run["stdout"].strip())
    print("Exit code:", run["code"])

print(f"\nALL {passed}/3 RUNTIME SMOKE TESTS PASSED")
