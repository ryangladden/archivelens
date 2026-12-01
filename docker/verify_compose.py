"""Verify that standalone CPU/GPU release Compose variants stay in sync.

Run from any directory: python docker/verify_compose.py (requires Docker Compose).
Only disposable placeholder environment files are created.
"""

import json
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def render(file: str, env_file: Path) -> dict:
    result = subprocess.run(
        ["docker", "compose", "--env-file", str(env_file), "-f", str(ROOT / file), "config", "--format", "json"],
        text=True,
        capture_output=True,
        check=True,
    )
    return json.loads(result.stdout)["services"]


def main() -> None:
    with tempfile.TemporaryDirectory(prefix="archivelens-compose-check-") as directory:
        temp = Path(directory)
        (temp / "worker.env").write_text("PROVIDER_PLACEHOLDER=unused\n")
        (temp / "model.yaml").write_text("# placeholder only\n")
        env = temp / ".env"
        env.write_text(
            "POSTGRES_PASSWORD=test\nDATABASE_URL=postgres://archivelens:test@postgres:5432/archivelens\n"
            "INTERNAL_SERVICE_TOKEN=test\nWORKER_SERVICE_TOKEN=test\nS3_ENDPOINT=https://storage.example.org\n"
            "S3_PUBLIC_ENDPOINT=https://storage.example.org\nS3_ACCESS_KEY_ID=test\nS3_SECRET_ACCESS_KEY=test\n"
            "S3_ADMIN_ACCESS_KEY_ID=test\nS3_ADMIN_SECRET_ACCESS_KEY=test\n"
            f"MODEL_PROVIDER_CONFIG_FILE={temp / 'model.yaml'}\nWORKER_SECRETS_FILE={temp / 'worker.env'}\n"
        )
        cpu, gpu = render("compose.yaml", env), render("compose.gpu.yaml", env)
        shared = set(cpu) & set(gpu)
        assert set(cpu) - shared == {"ml-cpu"} and set(gpu) - shared == {"ml-gpu"}
        for name in shared:
            assert cpu[name] == gpu[name], f"{name} differs across variants"
        for services in (cpu, gpu):
            assert "db-init" not in services and "storage-init" not in services
            assert services["server"]["environment"]["ARCHIVELENS_AUTO_INIT"] == "true"
            assert services["server"]["environment"]["S3_ADMIN_SECRET_ACCESS_KEY"] == "test"
            assert "APP_ORIGIN" not in services["server"]["environment"]
            worker = services["ml-cpu"] if "ml-cpu" in services else services["ml-gpu"]
            assert "DATABASE_URL" not in worker["environment"]
            assert "S3_ADMIN_SECRET_ACCESS_KEY" not in worker["environment"]
            assert "S3_SECRET_ACCESS_KEY" not in worker["environment"]
        assert gpu["ml-gpu"]["gpus"] and "gpus" not in cpu["ml-cpu"]
        print("CPU and GPU Compose variants match; server auto-init and worker isolation verified")


if __name__ == "__main__":
    main()
