package policy

import "testing"

func TestMandatoryDenySegmentsBasenamesAndExtensions(t *testing.T) {
	if !MandatoryDeny(".git") {
		t.Fatalf("expected .git to be denied")
	}
	if !MandatoryDeny(".git/config") {
		t.Fatalf("expected .git/config to be denied")
	}
	if !MandatoryDeny(".GIT/HEAD") {
		t.Fatalf("expected .GIT/HEAD to be denied")
	}
	if !MandatoryDeny(".env") {
		t.Fatalf("expected .env to be denied")
	}
	if !MandatoryDeny(".env.example") {
		t.Fatalf("expected .env.example to be denied")
	}
	if !MandatoryDeny("services/api/.env.local") {
		t.Fatalf("expected services/api/.env.local to be denied")
	}
	if !MandatoryDeny(".ssh/config") {
		t.Fatalf("expected .ssh/config to be denied")
	}
	if !MandatoryDeny(".aws/credentials") {
		t.Fatalf("expected .aws/credentials to be denied")
	}
	if !MandatoryDeny(".docker/config.json") {
		t.Fatalf("expected .docker/config.json to be denied")
	}
	if !MandatoryDeny("secrets/a.yml") {
		t.Fatalf("expected secrets/a.yml to be denied")
	}
	if !MandatoryDeny("id_ed25519") {
		t.Fatalf("expected id_ed25519 to be denied")
	}
	if !MandatoryDeny("ID_ED25519") {
		t.Fatalf("expected ID_ED25519 to be denied")
	}
	if !MandatoryDeny("certs/a.pem") {
		t.Fatalf("expected certs/a.pem to be denied")
	}
	if !MandatoryDeny("certs/A.PEM") {
		t.Fatalf("expected certs/A.PEM to be denied")
	}
	if !MandatoryDeny("Secretfile.yml") {
		t.Fatalf("expected Secretfile.yml to be denied")
	}
	if !MandatoryDeny("src/Secretfile.yml") {
		t.Fatalf("expected src/Secretfile.yml to be denied")
	}
	if !MandatoryDeny(".azure/config") {
		t.Fatalf("expected .azure/config to be denied")
	}
	if !MandatoryDeny(".kube/config") {
		t.Fatalf("expected .kube/config to be denied")
	}
	if !MandatoryDeny(".gnupg/pubring.kbx") {
		t.Fatalf("expected .gnupg/pubring.kbx to be denied")
	}
	if !MandatoryDeny(".password-store/site.gpg") {
		t.Fatalf("expected .password-store/site.gpg to be denied")
	}
	if !MandatoryDeny(".npmrc") {
		t.Fatalf("expected .npmrc to be denied")
	}
	if !MandatoryDeny(".pypirc") {
		t.Fatalf("expected .pypirc to be denied")
	}
	if !MandatoryDeny(".netrc") {
		t.Fatalf("expected .netrc to be denied")
	}
	if !MandatoryDeny(".gitsecrets.lock") {
		t.Fatalf("expected .gitsecrets.lock to be denied")
	}
	if !MandatoryDeny("credentials") {
		t.Fatalf("expected credentials to be denied")
	}
	if !MandatoryDeny("credentials.json") {
		t.Fatalf("expected credentials.json to be denied")
	}
	if !MandatoryDeny("credentials.yml") {
		t.Fatalf("expected credentials.yml to be denied")
	}
	if !MandatoryDeny("credentials.yaml") {
		t.Fatalf("expected credentials.yaml to be denied")
	}
	if !MandatoryDeny("kubeconfig") {
		t.Fatalf("expected kubeconfig to be denied")
	}
	if !MandatoryDeny("terraform.tfvars") {
		t.Fatalf("expected terraform.tfvars to be denied")
	}
	if !MandatoryDeny("id_rsa") {
		t.Fatalf("expected id_rsa to be denied")
	}
	if !MandatoryDeny("id_dsa") {
		t.Fatalf("expected id_dsa to be denied")
	}
	if !MandatoryDeny("id_ecdsa") {
		t.Fatalf("expected id_ecdsa to be denied")
	}
	if !MandatoryDeny("server.key") {
		t.Fatalf("expected server.key to be denied")
	}
	if !MandatoryDeny("store.p12") {
		t.Fatalf("expected store.p12 to be denied")
	}
	if !MandatoryDeny("store.pfx") {
		t.Fatalf("expected store.pfx to be denied")
	}
	if !MandatoryDeny("key.p8") {
		t.Fatalf("expected key.p8 to be denied")
	}
	if !MandatoryDeny("vault.kdbx") {
		t.Fatalf("expected vault.kdbx to be denied")
	}
}

func TestMandatoryDenyCachesAndGeneratedTrees(t *testing.T) {
	for _, rel := range []string{
		"node_modules/keep.js",
		".venv/bin/python",
		"venv/lib/site.txt",
		"pkg/__pycache__/a.pyc",
		".cache/pip/x",
		".npm/x",
		".pnpm/x",
		".yarn/x",
		".next/x",
		".turbo/x",
		".tox/x",
		".mypy_cache/x",
		".pytest_cache/x",
		".ruff_cache/x",
		"dist/app.js",
		"build/app.js",
		"target/debug/app",
		"tmp/scratch.txt",
		".tmp/scratch.txt",
		"coverage/lcov.info",
		".contextport/state.json",
		"var/contextport.db",
	} {
		if !MandatoryDeny(rel) {
			t.Fatalf("expected %s to be denied", rel)
		}
	}
}

func TestMandatoryDenyAllowsOrdinaryPaths(t *testing.T) {
	if MandatoryDeny("README.md") {
		t.Fatalf("expected README.md to be allowed")
	}
	if MandatoryDeny("src/main.go") {
		t.Fatalf("expected src/main.go to be allowed")
	}
	if MandatoryDeny("notes/notenv") {
		t.Fatalf("expected notes/notenv to be allowed")
	}
	if MandatoryDeny("src/secrets.txt") {
		t.Fatalf("expected src/secrets.txt to be allowed")
	}
	if MandatoryDeny("notes/environment") {
		t.Fatalf("expected notes/environment to be allowed")
	}
	if MandatoryDeny(".environment") {
		t.Fatalf("expected .environment to be allowed")
	}
	if MandatoryDeny(".github/workflows/ci.yml") {
		t.Fatalf("expected .github/workflows/ci.yml to be allowed")
	}
}

func TestBinaryPathExtensions(t *testing.T) {
	if !BinaryPath("a.7z") {
		t.Fatalf("expected .7z to be binary")
	}
	if !BinaryPath("a.a") {
		t.Fatalf("expected .a to be binary")
	}
	if !BinaryPath("a.avi") {
		t.Fatalf("expected .avi to be binary")
	}
	if !BinaryPath("a.bin") {
		t.Fatalf("expected .bin to be binary")
	}
	if !BinaryPath("a.bmp") {
		t.Fatalf("expected .bmp to be binary")
	}
	if !BinaryPath("a.bz2") {
		t.Fatalf("expected .bz2 to be binary")
	}
	if !BinaryPath("a.class") {
		t.Fatalf("expected .class to be binary")
	}
	if !BinaryPath("a.dll") {
		t.Fatalf("expected .dll to be binary")
	}
	if !BinaryPath("a.dylib") {
		t.Fatalf("expected .dylib to be binary")
	}
	if !BinaryPath("a.eot") {
		t.Fatalf("expected .eot to be binary")
	}
	if !BinaryPath("a.exe") {
		t.Fatalf("expected .exe to be binary")
	}
	if !BinaryPath("a.gif") {
		t.Fatalf("expected .gif to be binary")
	}
	if !BinaryPath("a.gz") {
		t.Fatalf("expected .gz to be binary")
	}
	if !BinaryPath("a.ico") {
		t.Fatalf("expected .ico to be binary")
	}
	if !BinaryPath("a.jar") {
		t.Fatalf("expected .jar to be binary")
	}
	if !BinaryPath("a.jpeg") {
		t.Fatalf("expected .jpeg to be binary")
	}
	if !BinaryPath("a.jpg") {
		t.Fatalf("expected .jpg to be binary")
	}
	if !BinaryPath("a.mov") {
		t.Fatalf("expected .mov to be binary")
	}
	if !BinaryPath("a.mp3") {
		t.Fatalf("expected .mp3 to be binary")
	}
	if !BinaryPath("a.mp4") {
		t.Fatalf("expected .mp4 to be binary")
	}
	if !BinaryPath("a.o") {
		t.Fatalf("expected .o to be binary")
	}
	if !BinaryPath("a.otf") {
		t.Fatalf("expected .otf to be binary")
	}
	if !BinaryPath("a.pdf") {
		t.Fatalf("expected .pdf to be binary")
	}
	if !BinaryPath("a.png") {
		t.Fatalf("expected .png to be binary")
	}
	if !BinaryPath("Photo.PNG") {
		t.Fatalf("expected .PNG to be binary")
	}
	if !BinaryPath("a.pyc") {
		t.Fatalf("expected .pyc to be binary")
	}
	if !BinaryPath("a.pyo") {
		t.Fatalf("expected .pyo to be binary")
	}
	if !BinaryPath("a.so") {
		t.Fatalf("expected .so to be binary")
	}
	if !BinaryPath("a.tar") {
		t.Fatalf("expected .tar to be binary")
	}
	if !BinaryPath("archive.tar.gz") {
		t.Fatalf("expected .gz in archive.tar.gz to be binary")
	}
	if !BinaryPath("a.ttf") {
		t.Fatalf("expected .ttf to be binary")
	}
	if !BinaryPath("a.wasm") {
		t.Fatalf("expected .wasm to be binary")
	}
	if !BinaryPath("a.webp") {
		t.Fatalf("expected .webp to be binary")
	}
	if !BinaryPath("a.woff") {
		t.Fatalf("expected .woff to be binary")
	}
	if !BinaryPath("a.woff2") {
		t.Fatalf("expected .woff2 to be binary")
	}
	if !BinaryPath("a.xz") {
		t.Fatalf("expected .xz to be binary")
	}
	if !BinaryPath("a.zip") {
		t.Fatalf("expected .zip to be binary")
	}
	if BinaryPath("src/main.go") {
		t.Fatalf("expected src/main.go not to be binary")
	}
	if BinaryPath("README.md") {
		t.Fatalf("expected README.md not to be binary")
	}
	if BinaryPath("Makefile") {
		t.Fatalf("expected Makefile not to be binary")
	}
}
