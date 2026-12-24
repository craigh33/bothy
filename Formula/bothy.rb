class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  head "https://github.com/craigh33/bothy.git", branch: "main"

  depends_on "go" => :build
  depends_on "jq"
  depends_on "kind"
  depends_on "kubernetes-cli"
  depends_on "kustomize"
  depends_on "python@3.14"
  depends_on "skaffold"

  def install
    system "go", "build", *std_go_args
  end

  test do
    assert_match "bothy", shell_output("#{bin}/bothy version")
    assert_match "bothy init", shell_output("#{bin}/bothy init --help")
  end
end
