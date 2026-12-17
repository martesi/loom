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

        baseHook = ''
          export GOBIN="$PWD/.bin"
          export PATH="$GOBIN:$PATH"

          # MyGo loads GTK and Vulkan by soname.
          export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath (with pkgs; [ gtk4 vulkan-loader glib.out gdk-pixbuf cairo pango libx11 libjpeg_turbo ])}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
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

        nativeSmokePackages = desktopPackages ++ (with pkgs; [
          stdenv.cc xvfb xvfb-run xdotool xprop imagemagick dejavu_fonts liberation_ttf
        ]);

        nativeSmokeHook = ''
          export GOBIN="$PWD/.bin"
          export PATH="$GOBIN:$PATH"
          export DISPLAY="''${DISPLAY:-:99}"
          export GDK_BACKEND=x11
          export NO_AT_BRIDGE=1
          export LD_LIBRARY_PATH="${pkgs.lib.makeLibraryPath (with pkgs; [ gtk4 vulkan-loader glib.out gdk-pixbuf cairo pango libx11 libjpeg_turbo ])}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
          export PKG_CONFIG_PATH="${pkgs.libx11.dev}/lib/pkgconfig''${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
          export FONTCONFIG_FILE="${pkgs.makeFontsConf {
            fontDirectories = with pkgs; [ dejavu_fonts liberation_ttf ];
          }}"

          export XDG_DATA_DIRS="${pkgs.mesa}/share''${GSETTINGS_SCHEMAS_PATH:+:$GSETTINGS_SCHEMAS_PATH}:''${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
        '';

        desktopPackages = with pkgs; [
          go go-task gtk4 vulkan-loader mesa glib gdk-pixbuf cairo pango
          pkg-config libx11.dev gsettings-desktop-schemas ffmpeg
        ];
        desktop = pkgs.mkShell {
          packages = desktopPackages;
          shellHook = baseHook + softwareHook;
        };
      in {
        devShells.default = desktop;
        devShells.packaging = pkgs.mkShell {
          packages = desktopPackages ++ [ pkgs.nsis pkgs.nfpm ]
            ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [ pkgs.squashfsTools pkgs.curl pkgs.patchelf ];
          shellHook = baseHook + softwareHook;
        };
        devShells.native-smoke = pkgs.mkShell {
          packages = nativeSmokePackages;
          shellHook = nativeSmokeHook;
        };
      });
}
