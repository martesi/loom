# Loom agent instructions

Use an isolated worktree and temporary fixture repositories. Never test
writes against a personal image collection.

- Development: `nix develop -c task dev`.
- Go checks: `nix develop -c go test ./...` and
  `nix develop -c go -C native-ui test ./...`.
- Native desktop changes: `nix develop .#native-smoke -c task test:native-window-smoke`.
  Verify changed interactions and one adjacent path after resize or re-entry.
- Installer changes: `nix develop .#packaging -c task package GOOS=windows`.
  Test user and machine scopes without installing.
- Keep repository formats, native parity fixtures and reference images intact.
