{
  lib,
  buildGoModule,
  go_1_27,
  version ? "dev",
}:

(buildGoModule.override { go = go_1_27; }) {
  pname = "faster-net";
  inherit version;

  src = lib.fileset.toSource {
    root = ./..;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      ../cmd
      ../internal
    ];
  };

  vendorHash = "sha256-e+0qa1EZ/+G7jsOZ+1P49PMmdqalOHpTMpRtHl5TXfY=";
  subPackages = [ "cmd/faster-net" ];
  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
  ];

  # The tests bind to loopback aliases and connect to local listeners; the sandbox allows that.
  doCheck = true;

  meta = {
    description = "Use all your network adapters at once: balances connections across Wi-Fi, Ethernet and tethers";
    homepage = "https://github.com/Akshay82480sharma/faster-net";
    license = with lib.licenses; [
      asl20
      mit
    ];
    mainProgram = "faster-net";
    platforms = lib.platforms.linux ++ lib.platforms.windows;
  };
}
