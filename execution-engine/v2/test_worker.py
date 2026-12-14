import unittest
from worker import build_container_args, validate_request


JOB_ID = "a" * 32


class WorkerTests(unittest.TestCase):

    def test_valid_request(self):
        validate_request(
            "python", "print(42)", "", 2000, 128
        )

    def test_unsupported_language(self):
        with self.assertRaises(ValueError):
            validate_request(
                "bash", "echo hello", "", 2000, 128
            )

    def test_invalid_timeout(self):
        for timeout in [0, 6000, -1, True]:
            with self.assertRaises(ValueError):
                validate_request(
                    "python", "print(42)", "", timeout, 128
                )

    def test_invalid_memory(self):
        for memory in [0, 512, -1, True]:
            with self.assertRaises(ValueError):
                validate_request(
                    "python", "print(42)", "", 2000, memory
                )

    def test_source_limit(self):
        with self.assertRaises(ValueError):
            validate_request(
                "python", "x" * 65537, "", 2000, 128
            )

    def test_stdin_limit(self):
        with self.assertRaises(ValueError):
            validate_request(
                "python", "print(42)", "x" * 16385, 2000, 128
            )

    def test_security_flags(self):
        for language in ["python", "go", "javascript"]:
            args = build_container_args(
                language, "run", JOB_ID, 128
            )

            for flag in [
                "--runtime=runsc",
                "--network=none",
                "--cap-drop=ALL",
                "--read-only",
                "--user=65532:65532",
                "--security-opt=no-new-privileges=true",
                "--pids-limit=64",
                "--pull=never",
                "--log-driver=none",
            ]:
                self.assertIn(flag, args)

            self.assertNotIn("--privileged", args)
            self.assertNotIn("--volume", args)
            self.assertNotIn("--mount", args)

    def test_go_compile_memory(self):
        args = build_container_args(
            "go", "compile", JOB_ID, 128
        )

        self.assertEqual(
            args[args.index("--memory") + 1], "512m"
        )

    def test_invalid_job_id(self):
        with self.assertRaises(ValueError):
            build_container_args(
                "python", "run", "../invalid", 128
            )

    def test_invalid_phase(self):
        with self.assertRaises(ValueError):
            build_container_args(
                "python", "compile", JOB_ID, 128
            )


if __name__ == "__main__":
    unittest.main()
