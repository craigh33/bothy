class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  url "https://github.com/craigh33/bothy.git",
      tag:      "v0.5.0",
      revision: "91b35898559690f637fe0747ead0307c543b58b1"
  head "https://github.com/craigh33/bothy.git", branch: "main"

  depends_on "go" => :build
  depends_on "kind"
  depends_on "kubernetes-cli"
  depends_on "kustomize"
  depends_on "skaffold"

  def install
    ldflags = "-X main.version=v#{version}" unless build.head?
    system "go", "build", *std_go_args(ldflags:)
  end

  test do
    assert_match "bothy v#{version}", shell_output("#{bin}/bothy version") unless build.head?
    assert_match "bothy init", shell_output("#{bin}/bothy init --help")
  end
end
