class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  url "https://github.com/craigh33/bothy.git",
      tag:      "v0.8.0",
      revision: "11b7c1696b05fbab91add743de1c60883c387a4b"
  head "https://github.com/craigh33/bothy.git", branch: "main"

  depends_on "go" => :build
  depends_on "kind"
  depends_on "kubernetes-cli"
  depends_on "kustomize"
  depends_on "skaffold"

  def install
    ldflags = "-X main.version=v#{version}" unless build.head?
    target = File.exist?("cmd/main.go") ? "./cmd" : "."
    system "go", "build", *std_go_args(ldflags:), target
  end

  test do
    assert_match "bothy v#{version}", shell_output("#{bin}/bothy version") unless build.head?
    assert_match "bothy init", shell_output("#{bin}/bothy init --help")
  end
end
