class Bothy < Formula
  desc "Run and watch local Kubernetes development stacks"
  homepage "https://github.com/craigh33/bothy"
  url "https://github.com/craigh33/bothy.git",
      tag:      "v0.9.0",
      revision: "43cc227c7fffc912d6fbc63bb4c33fb138b784d7"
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
    system "go", "build", *std_go_args(ldflags:, output: libexec/"bothy"), "./cmd"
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
