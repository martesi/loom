{
  description = "Loom dev environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };

        # Wails v3 CLI. nixpkgs carries it as pkgs.wails3, pinned here via
        # flake.lock — keep that in lockstep with github.com/wailsapp/wails/v3
        # in go.mod: the CLI generates and consumes code that the library
        # must agree with.
        baseHook = ''
          export GOBIN="$PWD/.bin"
          export PATH="$GOBIN:$PATH"

          # MyGo loads GTK and Vulkan by soname.
          export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath (with pkgs; [ gtk4 vulkan-loader glib.out gdk-pixbuf cairo pango libx11 ])}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
          export FONTCONFIG_FILE="''${FONTCONFIG_FILE:-${pkgs.makeFontsConf {
            fontDirectories = with pkgs; [ dejavu_fonts liberation_ttf ];
          }}}"

          # GTK's file dialog reads GSettings, and GIO treats "no schemas
          # installed" as a g_error — i.e. abort(), taking the whole app down
          # the moment the picker opens. glib's setup hook collects the schema
          # dirs into GSETTINGS_SCHEMAS_PATH but nothing puts them on the path
          # GIO actually searches, so do that here.
          export XDG_DATA_DIRS="$GSETTINGS_SCHEMAS_PATH''${XDG_DATA_DIRS:+:$XDG_DATA_DIRS}"

          # No at-spi bus in a headless session.
          export NO_AT_BRIDGE=1
        '';

        softwareHook = ''
          # Software fallback for headless CI and WSL.
          if [ -n "''${WSL_DISTRO_NAME:-}" ] || [ -n "''${WSL_INTEROP:-}" ] || [ ! -e /dev/dri/renderD128 ]; then
            # Use this shell's Mesa rather than whatever the host exposes. The
            # host ICD set can be a single unusable driver (powervr on WSL),
            # which is what makes zink fail with "failed to choose pdev" and
            # EGL fall over with "failed to get driver name for fd -1".
            export LIBGL_DRIVERS_PATH="${pkgs.mesa}/lib/dri"
            export __EGL_VENDOR_LIBRARY_DIRS="''${__EGL_VENDOR_LIBRARY_DIRS:-${pkgs.mesa}/share/glvnd/egl_vendor.d}"
            export __EGL_VENDOR_LIBRARY_FILENAMES="${pkgs.mesa}/share/glvnd/egl_vendor.d/50_mesa.json"

            # Lavapipe, the software Vulkan ICD. VK_DRIVER_FILES is the current
            # name, VK_ICD_FILENAMES the one older loaders still read.
            VK_ICD_FILENAMES="$(echo ${pkgs.mesa}/share/vulkan/icd.d/lvp_icd.*.json)"
            export VK_ICD_FILENAMES
            export VK_DRIVER_FILES="$VK_ICD_FILENAMES"

            # Take the software paths directly instead of letting Mesa probe
            # for hardware, fail, and log its way down to them.
            export LIBGL_ALWAYS_SOFTWARE=1
            export GALLIUM_DRIVER=llvmpipe
            export GSK_RENDERER=cairo
          fi
        '';

        e2ePackages = [
          pkgs.chromium
          pkgs.xvfb
          pkgs.xdpyinfo
          pkgs.xdotool
          # `import` for screenshots (see .agents/skills/e2e/references/).
          pkgs.imagemagick
        ];

        nativeSmokePackages = [
          pkgs.go
          pkgs.go-task
          pkgs.gtk4
          pkgs.vulkan-loader
          pkgs.mesa
          pkgs.glib
          pkgs.gdk-pixbuf
          pkgs.cairo
          pkgs.pango
          pkgs.stdenv.cc
          pkgs.pkg-config
          pkgs.libx11.dev
          pkgs.xvfb
          pkgs.xvfb-run
          pkgs.xdotool
          pkgs.xprop
          pkgs.imagemagick
          pkgs.ffmpeg
          pkgs.gsettings-desktop-schemas
          pkgs.dejavu_fonts
          pkgs.liberation_ttf
        ];

        nativeSmokeHook = ''
          export GOBIN="$PWD/.bin"
          export PATH="$GOBIN:$PATH"
          export DISPLAY="''${DISPLAY:-:99}"
          export GDK_BACKEND=x11
          export NO_AT_BRIDGE=1
          export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath (with pkgs; [ gtk4 vulkan-loader glib.out gdk-pixbuf cairo pango libx11 ])}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
          export PKG_CONFIG_PATH="${pkgs.libx11.dev}/lib/pkgconfig''${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
          export FONTCONFIG_FILE="${pkgs.makeFontsConf {
            fontDirectories = with pkgs; [ dejavu_fonts liberation_ttf ];
          }}"

          export XDG_DATA_DIRS="${pkgs.mesa}/share''${GSETTINGS_SCHEMAS_PATH:+:$GSETTINGS_SCHEMAS_PATH}:''${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
        '';

        wslGpuChromium = pkgs.writeShellScript "chromium-wsl-gpu" ''
          exec ${pkgs.chromium}/bin/chromium --ozone-platform=x11 --use-gl=angle --use-angle=gl "$@"
        '';

        gpuHook = ''
          unset LIBGL_ALWAYS_SOFTWARE LIBGL_DRIVERS_PATH __EGL_VENDOR_LIBRARY_FILENAMES
          unset VK_ICD_FILENAMES VK_DRIVER_FILES GSK_RENDERER
          unset WAYLAND_DISPLAY
          export GALLIUM_DRIVER=d3d12
          export LD_LIBRARY_PATH="/run/opengl-driver/lib:/usr/lib/wsl/lib:$LD_LIBRARY_PATH"
          export __EGL_VENDOR_LIBRARY_DIRS=/run/opengl-driver/share/glvnd/egl_vendor.d
          export DISPLAY="''${DISPLAY:-:99}"
          export CHROMIUM_BIN="${wslGpuChromium}"
        '';

        commonBuildInputs = [
          # wails3 CLI (server bindings, packaging). Library itself comes
          # from go.mod via `go build`.
          pkgs.wails3
          pkgs.go
          pkgs.go-task
          pkgs.gtk4
          pkgs.gsettings-desktop-schemas
          pkgs.pkg-config
          pkgs.libx11.dev
          # Both: bun builds/tests the frontend, node runs the agent harness
          # (`node .agents/skills/e2e/scripts/harness.ts`) and Playwright.
          pkgs.nodejs
          pkgs.bun
          # Runtime dep: internal/media/processor.go shells out to ffmpeg for
          # transcoding/thumbnails (docs/init.md). Tests skip if absent.
          pkgs.ffmpeg

          # Graphics stack. Nothing here pulls in a GPU: mesa carries the
          # llvmpipe/swrast DRI drivers and the lavapipe Vulkan ICD, which are
          # what GTK4 and Chromium fall back to when there is no render node.
          pkgs.mesa
          pkgs.libglvnd
          pkgs.libgbm
          pkgs.vulkan-loader

          # Virtual X server, for running the app with no display attached.
          pkgs.xvfb-run
        ];
      in
      {
        devShells.default = pkgs.mkShell {
          buildInputs = commonBuildInputs;
          shellHook = baseHook + softwareHook;
        };

        # GUI/test closure (Xvfb, xdotool, screenshots) split out from `default`
        # so everyday development doesn't pay for it — see
        # docs/panel-unification-plan.md's e2e verification steps, which are
        # the only thing that needs this shell.
        devShells.e2e = pkgs.mkShell {
          buildInputs = commonBuildInputs ++ e2ePackages;
          shellHook = baseHook + softwareHook + ''
            export DISPLAY="''${DISPLAY:-:99}"
            export CHROMIUM_BIN="${pkgs.chromium}/bin/chromium"
          '';
        };

        # MyGo uses GTK 4 and Vulkan or CPU rendering. Keep the X11
        # smoke shell independent from Chromium and WebKitGTK.
        devShells.native-smoke = pkgs.mkShell {
          packages = nativeSmokePackages;
          shellHook = nativeSmokeHook;
        };

        devShells.e2e-wsl-gpu = pkgs.mkShell {
          buildInputs = commonBuildInputs ++ e2ePackages;
          shellHook = baseHook + gpuHook;
        };

      });
}
