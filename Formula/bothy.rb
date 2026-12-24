class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  url "https://github.com/craigh33/bothy.git",
      tag:      "v0.4.0",
      revision: "61b0e9703dcb1792927f7a418aaabeed1d6041e5"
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
