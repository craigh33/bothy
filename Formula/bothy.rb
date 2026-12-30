class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  url "https://github.com/craigh33/bothy.git",
      tag:      "v0.8.0",
      revision: "11b7c1696b05fbab91add743de1c60883c387a4b"
  head "https://github.com/craigh33/bothy.git", branch: "main"

  depends_on "go" => :build
  depends_on "docker"
  depends_on "docker-buildx"
  depends_on "docker-compose"
  depends_on "helm@3"
  depends_on "kind"
  depends_on "kubernetes-cli"
  depends_on "kustomize"
  depends_on "skaffold"

  def install
    ldflags = "-X main.version=v#{version}" unless build.head?
    target = File.exist?("cmd/main.go") ? "./cmd" : "."
    system "go", "build", *std_go_args(ldflags:, output: libexec/"bothy"), target
    (bin/"bothy").write_env_script libexec/"bothy", PATH: "#{formula_opt_bin("helm@3")}:$PATH"
  end

  def caveats
    <<~EOS
      Start a Docker-compatible engine for Kind or Compose.
      Bothy leaves engine selection and Docker settings unchanged.
    EOS
  end

  test do
    %w[docker docker-buildx docker-compose kind kubectl kustomize skaffold].each do |tool|
      assert_predicate HOMEBREW_PREFIX/"bin"/tool, :executable?
    end
    assert_match "v3.", shell_output("#{formula_opt_bin("helm@3")}/helm version --short")
    assert_match "bothy v#{version}", shell_output("#{bin}/bothy version") unless build.head?
    assert_match "bothy init", shell_output("#{bin}/bothy init --help")
  end
end
