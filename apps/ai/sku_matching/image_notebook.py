"""Reusable fixture workflow and clean-kernel notebook runner; local files only."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

from .artifacts import check_output
from .image_fixture import create
from .io import require
from .pair_models import sha_file, write_json


def workflow(out, image_model_dir=None):
    out = check_output(out, True)
    out.mkdir(parents=True)
    create(out/"source")
    def run(module, *arguments):
        command = [sys.executable, "-m", "sku_matching"+("."+module if module else ""), *map(str, arguments)]
        result = subprocess.run(command, capture_output=True, text=True, encoding="utf-8", errors="replace")
        require(result.returncode == 0, "fixture CLI failed: "+module+" "+result.stderr[-2500:])
        return result.stdout
    run("", "prepare", "--source", "synthetic", "--catalog", out/"source/catalog.json", "--images-root", out/"source/images", "--out", out/"dataset")
    run("retrieval_cli", "fit", "--dataset", out/"dataset", "--out", out/"index")
    common = ["--dataset", out/"dataset", "--index", out/"index"]
    run("pair_cli", "train", *common, "--out", out/"m2-raw")
    raw_sha = sha_file(out/"m2-raw/registry.json")
    run("pair_cli", "calibrate", *common, "--artifact", out/"m2-raw", "--trusted-registry-sha", raw_sha, "--out", out/"m2-frozen")
    frozen_sha = sha_file(out/"m2-frozen/registry.json")
    image_args = ["--image-model-dir", image_model_dir, "--image-cache", out/"image-cache"] if image_model_dir else []
    image_common = ["--dataset", out/"dataset", "--m2-artifact", out/"m2-frozen", "--trusted-m2-sha", frozen_sha, "--images-root", out/"source/images", *image_args]
    run("image_cli", "train", *image_common, "--m2-training", out/"m2-raw", "--trusted-training-sha", raw_sha, "--out", out/"m3")
    image_sha = sha_file(out/"m3/registry.json")
    evaluation_args = [*image_common, "--artifact", out/"m3", "--trusted-registry-sha", image_sha, "--index", out/"index"]
    run("image_cli", "seal", *evaluation_args, "--out", out/"sealed")
    protocol_sha = sha_file(out/"sealed/protocol.json")
    heldout = [*evaluation_args, "--split", "test", "--allow-heldout-test", "--protocol", out/"sealed/protocol.json", "--trusted-protocol-sha", protocol_sha]
    run("image_cli", "evaluate", *heldout, "--out", out/"evaluation")
    run("image_cli", "infer", *heldout, "--out", out/"inference")
    report = {"version": "1.0.0", "source": "self-authored geometric fixture", "m2_registry_sha256": frozen_sha, "m3_registry_sha256": image_sha,
              "protocol_sha256": protocol_sha, "evaluation_sha256": sha_file(out/"evaluation/evaluation-report.json"), "high_enabled": False}
    write_json(out/"workflow.json", report)
    return report


def smoke(notebook, out):
    """Execute every code cell in a new kernel, retaining the source notebook clean."""
    from jupyter_client import KernelManager
    out = check_output(out, True)
    out.mkdir(parents=True)
    data = json.loads(Path(notebook).read_text(encoding="utf-8"))
    manager = KernelManager(kernel_name="python3")
    manager.kernel_spec.argv = [sys.executable, "-m", "ipykernel_launcher", "-f", "{connection_file}"]
    manager.start_kernel(cwd=str(Path(__file__).resolve().parents[1]))
    client = manager.client()
    client.start_channels()
    transcript, executed = [], 0
    try:
        client.wait_for_ready(timeout=60)
        # Notebook parameters supplied explicitly; no private dataset is passed.
        initialization = f"import os; os.environ['AI03_NOTEBOOK_OUT']={str(out/'workflow')!r}"
        cells = [initialization]+["".join(cell["source"]) for cell in data["cells"] if cell["cell_type"] == "code"]
        for source in cells:
            message_id = client.execute(source)
            while True:
                message = client.get_iopub_msg(timeout=600)
                if message.get("parent_header", {}).get("msg_id") != message_id:
                    continue
                kind, content = message["msg_type"], message["content"]
                if kind == "error":
                    raise RuntimeError(content["ename"]+": "+content["evalue"])
                if kind == "stream":
                    transcript.append(content["text"])
                if kind == "status" and content["execution_state"] == "idle":
                    break
            reply = client.get_shell_msg(timeout=30)
            require(reply["content"]["status"] == "ok", "notebook kernel failed")
            executed += 1
    finally:
        client.stop_channels()
        manager.shutdown_kernel(now=True)
    report = {"status": "PASS", "fresh_kernel": True, "code_cells_executed": executed-1, "source_notebook_sha256": sha_file(notebook), "remote_colab": "NOT_RUN"}
    write_json(out/"smoke.json", report)
    (out/"transcript.txt").write_text("".join(transcript), encoding="utf-8")
    return report


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("workflow", "smoke"))
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--image-model-dir", type=Path)
    parser.add_argument("--notebook", type=Path)
    args = parser.parse_args(argv)
    report = workflow(args.out, args.image_model_dir) if args.command == "workflow" else smoke(args.notebook, args.out)
    print(json.dumps(report, sort_keys=True))


if __name__ == "__main__":
    main()
