//go:build windows

package nativeui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func createRepositoryPathAlias(target, alias string) error {
	symlinkErr := os.Symlink(target, alias)
	if symlinkErr == nil {
		return nil
	}
	return classifyRepositoryPathAliasFailure(symlinkErr)
}

func classifyRepositoryPathAliasFailure(err error) error {
	unsupported := errors.Is(err, errors.ErrUnsupported) ||
		errors.Is(err, windows.ERROR_NOT_SUPPORTED) ||
		errors.Is(err, windows.ERROR_INVALID_FUNCTION) ||
		errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD)
	if unsupported {
		return fmt.Errorf("%w: create directory symlink: %w", errRepositoryPathAliasUnavailable, err)
	}
	return fmt.Errorf("create directory symlink: %w", err)
}

func TestWindowsRepositoryPathAliasClassifierSyntheticUnsupportedAndPrivilege(t *testing.T) {
	// Synthetic: these OS errors are difficult to produce deterministically in
	// a hosted test environment. Real destination/path errors use os.Symlink.
	for _, cause := range []error{
		errors.ErrUnsupported,
		windows.ERROR_NOT_SUPPORTED,
		windows.ERROR_INVALID_FUNCTION,
		windows.ERROR_PRIVILEGE_NOT_HELD,
	} {
		classified := classifyRepositoryPathAliasFailure(cause)
		if !errors.Is(classified, errRepositoryPathAliasUnavailable) || !errors.Is(classified, cause) {
			t.Errorf("synthetic Windows symlink error %v classified as %v, want unavailable with original cause", cause, classified)
		}
	}
}

func TestWindowsRepositoryPathAliasClassifierSyntheticAccessDeniedRemainsFailure(t *testing.T) {
	// Synthetic: ACCESS_DENIED is intentionally not treated as privilege-not-held.
	cause := windows.ERROR_ACCESS_DENIED
	classified := classifyRepositoryPathAliasFailure(cause)
	if errors.Is(classified, errRepositoryPathAliasUnavailable) || !errors.Is(classified, cause) {
		t.Fatalf("synthetic Windows ACCESS_DENIED = %v, want a wrapped non-skippable failure", classified)
	}
}

var errWindowsFixtureACLUnavailable = errors.New("temporary fixture ACL unavailable")

type windowsFixtureSecurityState struct {
	owner          string
	ownerPresent   bool
	ownerDefaulted bool
	group          string
	groupPresent   bool
	groupDefaulted bool
	daclNil        bool
	daclDefaulted  bool
	aclRevision    byte
	aces           [][]byte
	control        windows.SECURITY_DESCRIPTOR_CONTROL
}

func snapshotWindowsFixtureSecurityState(sd *windows.SECURITY_DESCRIPTOR) (windowsFixtureSecurityState, error) {
	var state windowsFixtureSecurityState
	if sd == nil {
		return state, errors.New("read nil temporary fixture security descriptor")
	}

	owner, ownerDefaulted, err := sd.Owner()
	if err != nil {
		return state, fmt.Errorf("read temporary fixture owner: %w", err)
	}
	group, groupDefaulted, err := sd.Group()
	if err != nil {
		return state, fmt.Errorf("read temporary fixture group: %w", err)
	}
	dacl, daclDefaulted, err := sd.DACL()
	if err != nil {
		return state, fmt.Errorf("read temporary fixture DACL: %w", err)
	}
	control, _, err := sd.Control()
	if err != nil {
		return state, fmt.Errorf("read temporary fixture security control: %w", err)
	}

	state.owner, state.ownerPresent = windowsFixtureSID(owner)
	state.ownerDefaulted = ownerDefaulted
	state.group, state.groupPresent = windowsFixtureSID(group)
	state.groupDefaulted = groupDefaulted
	state.daclNil = dacl == nil
	state.daclDefaulted = daclDefaulted
	state.control = control
	if dacl != nil {
		state.aclRevision = *(*byte)(unsafe.Pointer(dacl))
		state.aces = make([][]byte, dacl.AceCount)
		for index := uint32(0); index < uint32(dacl.AceCount); index++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, index, &ace); err != nil {
				return state, fmt.Errorf("read temporary fixture DACL ACE %d: %w", index, err)
			}
			aceSize := int(ace.Header.AceSize)
			if aceSize < int(unsafe.Sizeof(windows.ACE_HEADER{})) {
				return state, fmt.Errorf("temporary fixture DACL ACE %d has invalid size %d", index, aceSize)
			}
			state.aces[index] = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ace)), aceSize)...)
		}
	}
	return state, nil
}

func windowsFixtureSID(sid *windows.SID) (string, bool) {
	if sid == nil {
		return "", false
	}
	return sid.String(), true
}

func (want windowsFixtureSecurityState) difference(got windowsFixtureSecurityState) error {
	if want.owner != got.owner || want.ownerPresent != got.ownerPresent || want.ownerDefaulted != got.ownerDefaulted ||
		want.group != got.group || want.groupPresent != got.groupPresent || want.groupDefaulted != got.groupDefaulted {
		return errors.New("temporary fixture owner or group changed during ACL test")
	}
	if want.daclNil != got.daclNil || want.daclDefaulted != got.daclDefaulted {
		return errors.New("temporary fixture DACL presence/defaulted state changed during ACL test")
	}
	if want.aclRevision != got.aclRevision {
		return errors.New("temporary fixture DACL revision changed during ACL test")
	}
	const controlMask = windows.SE_OWNER_DEFAULTED | windows.SE_GROUP_DEFAULTED |
		windows.SE_DACL_PRESENT | windows.SE_DACL_DEFAULTED |
		windows.SE_DACL_AUTO_INHERIT_REQ | windows.SE_DACL_PROTECTED
	if want.control&controlMask != got.control&controlMask {
		return fmt.Errorf("temporary fixture DACL protection or inheritance controls changed: got %#x, want %#x",
			got.control&controlMask, want.control&controlMask)
	}
	if want.control&windows.SE_DACL_AUTO_INHERITED != 0 && got.control&windows.SE_DACL_AUTO_INHERITED == 0 {
		return errors.New("temporary fixture DACL lost its auto-inherited control state")
	}
	// Windows may set SE_DACL_AUTO_INHERITED when an unprotected DACL is
	// reapplied. The marker can be added by that operation; exact ACE bytes,
	// inherited ACE flags, and DACL protection/inheritance controls are checked.
	if len(want.aces) != len(got.aces) {
		return fmt.Errorf("temporary fixture DACL ACE count changed: got %d, want %d", len(got.aces), len(want.aces))
	}
	for index := range want.aces {
		if !bytes.Equal(want.aces[index], got.aces[index]) {
			return fmt.Errorf("temporary fixture DACL ACE %d changed or moved during ACL test", index)
		}
	}
	return nil
}

func windowsFixtureDACLWriteInformation(control windows.SECURITY_DESCRIPTOR_CONTROL) windows.SECURITY_INFORMATION {
	information := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		return information | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return information | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
}

func TestWindowsRepositoryPathAliasDeniedByFixtureACLIsNotSkipped(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "restricted %TEMP% parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target %TEMP% file")
	if err := os.WriteFile(targetPath, []byte("target"), 0o600); err != nil {
		t.Fatal(err)
	}
	aliasPath := filepath.Join(parent, "alias %TEMP%")
	registerRepositoryPathAliasCleanup(t, aliasPath)

	restore, err := installFixtureDenySymlinkParentACL(t, parent)
	if errors.Is(err, errWindowsFixtureACLUnavailable) {
		t.Skipf("cannot safely install a reversible deny ACL on the temporary fixture: %v", err)
	}
	if err != nil {
		t.Fatalf("install temporary fixture deny ACL: %v", err)
	}

	probe, probeErr := os.CreateTemp(parent, ".write-access-probe-*")
	if probeErr == nil {
		probePath := probe.Name()
		if err := probe.Close(); err != nil {
			t.Fatalf("close temporary ACL write probe: %v", err)
		}
		if err := os.Remove(probePath); err != nil {
			t.Fatalf("remove temporary ACL write probe: %v", err)
		}
		if err := restore(); err != nil {
			t.Fatalf("restore temporary fixture ACL after ineffective deny: %v", err)
		}
		t.Skip("the current token can still create files in the fixture after the deny ACL was applied")
	}
	if !errors.Is(probeErr, windows.ERROR_ACCESS_DENIED) {
		if err := restore(); err != nil {
			t.Fatalf("restore temporary fixture ACL after unexpected probe error %v: %v", probeErr, err)
		}
		t.Fatalf("ordinary file-create probe error = %v, want Windows ACCESS_DENIED from the fixture DACL", probeErr)
	}

	aliasErr := createRepositoryPathAlias(targetPath, aliasPath)
	if err := restore(); err != nil {
		t.Fatalf("restore temporary fixture ACL after symlink attempt: %v", err)
	}
	if aliasErr == nil {
		if err := os.Remove(aliasPath); err != nil {
			t.Fatalf("remove alias created despite the deny ACL: %v", err)
		}
		t.Skip("the symlink API succeeded despite the fixture's verified file-create denial")
	}
	// Access denial is the behavior under test, so it must never enter a skip
	// path even if the helper also marks the error unavailable.
	if errors.Is(aliasErr, windows.ERROR_ACCESS_DENIED) {
		if errors.Is(aliasErr, errRepositoryPathAliasUnavailable) {
			t.Fatalf("actual Windows ACCESS_DENIED was incorrectly classified as symlink unavailable: %v", aliasErr)
		}
		return
	}
	if errors.Is(aliasErr, errRepositoryPathAliasUnavailable) {
		for _, cause := range []error{
			errors.ErrUnsupported,
			windows.ERROR_NOT_SUPPORTED,
			windows.ERROR_INVALID_FUNCTION,
			windows.ERROR_PRIVILEGE_NOT_HELD,
		} {
			if errors.Is(aliasErr, cause) {
				t.Skipf("Windows reports definitive symlink unavailability (%v): %v", cause, aliasErr)
			}
		}
		t.Fatalf("symlink helper marked error unavailable without a preserved definitive unsupported/privilege cause: %v", aliasErr)
	}
	t.Fatalf("symlink helper error under the verified fixture deny ACL = %v, want non-skippable Windows ACCESS_DENIED", aliasErr)
}

func installFixtureDenySymlinkParentACL(t *testing.T, path string) (func() error, error) {
	t.Helper()
	securityInformation := windows.SECURITY_INFORMATION(
		windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION)
	original, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, securityInformation)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
			return nil, fmt.Errorf("%w: cannot read temporary fixture DACL: %w", errWindowsFixtureACLUnavailable, err)
		}
		return nil, fmt.Errorf("read temporary fixture DACL: %w", err)
	}
	originalDACL, _, err := original.DACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return nil, fmt.Errorf("%w: temporary fixture has no restorable DACL", errWindowsFixtureACLUnavailable)
	}
	if err != nil {
		return nil, fmt.Errorf("read temporary fixture DACL: %w", err)
	}
	originalState, err := snapshotWindowsFixtureSecurityState(original)
	if err != nil {
		return nil, fmt.Errorf("snapshot original temporary fixture security state: %w", err)
	}

	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("read current user SID for fixture DACL: %w", err)
	}
	var pinner runtime.Pinner
	pinner.Pin(tokenUser.User.Sid)
	defer pinner.Unpin()
	denyACL, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.ACCESS_MASK(windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA),
		AccessMode:        windows.DENY_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(tokenUser.User.Sid),
		},
	}}, originalDACL)
	if err != nil {
		return nil, fmt.Errorf("build temporary fixture deny ACL: %w", err)
	}

	restored := false
	restore := func() error {
		setErr := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windowsFixtureDACLWriteInformation(originalState.control),
			nil, nil, originalDACL, nil)
		current, readErr := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, securityInformation)
		if readErr != nil {
			return errors.Join(setErr, fmt.Errorf("verify restored temporary fixture DACL: %w", readErr))
		}
		currentState, stateErr := snapshotWindowsFixtureSecurityState(current)
		if stateErr != nil {
			return errors.Join(setErr, fmt.Errorf("snapshot restored temporary fixture security state: %w", stateErr))
		}
		if difference := originalState.difference(currentState); difference != nil {
			return errors.Join(setErr, difference)
		}
		if setErr != nil {
			return fmt.Errorf("SetNamedSecurityInfo reported an error although the original temporary fixture security state matches: %w", setErr)
		}
		restored = true
		return nil
	}
	t.Cleanup(func() {
		if restored {
			return
		}
		if err := restore(); err != nil {
			t.Errorf("restore temporary fixture DACL during cleanup: %v", err)
		}
	})

	applyErr := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windowsFixtureDACLWriteInformation(originalState.control),
		nil, nil, denyACL, nil)
	if applyErr == nil {
		return restore, nil
	}
	if err := restore(); err != nil {
		return nil, fmt.Errorf("apply temporary fixture deny ACL: %v; restore original ACL: %w", applyErr, err)
	}
	if errors.Is(applyErr, windows.ERROR_ACCESS_DENIED) || errors.Is(applyErr, windows.ERROR_PRIVILEGE_NOT_HELD) {
		return nil, fmt.Errorf("%w: cannot apply temporary fixture deny ACL: %w", errWindowsFixtureACLUnavailable, applyErr)
	}
	return nil, fmt.Errorf("apply temporary fixture deny ACL: %w", applyErr)
}
