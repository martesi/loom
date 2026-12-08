//go:build windows

package nativeui

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errWindowsFixtureACLUnavailable = errors.New("temporary fixture ACL unavailable")

type windowsFixtureSecurityInfoReader func(
	name string,
	objectType windows.SE_OBJECT_TYPE,
	securityInformation windows.SECURITY_INFORMATION,
) (*windows.SECURITY_DESCRIPTOR, error)

type windowsFixtureSecurityInfoWriter func(
	name string,
	objectType windows.SE_OBJECT_TYPE,
	securityInformation windows.SECURITY_INFORMATION,
	owner, group *windows.SID,
	dacl, sacl *windows.ACL,
) error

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
		// x/sys/windows keeps the ACL header fields private; the native revision is its first byte.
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
	wantAutoInherited := want.control&windows.SE_DACL_AUTO_INHERITED != 0
	gotAutoInherited := got.control&windows.SE_DACL_AUTO_INHERITED != 0
	if wantAutoInherited != gotAutoInherited && (wantAutoInherited || want.control&windows.SE_DACL_PROTECTED != 0) {
		return errors.New("temporary fixture DACL auto-inherited control state changed")
	}
	// Windows may add SE_DACL_AUTO_INHERITED while reapplying an unprotected
	// DACL. A protected DACL must retain its marker exactly; ACE bytes, inherited
	// ACE flags, and the DACL protection/inheritance controls are checked above.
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

func newWindowsFixtureSecurityDescriptor(
	t *testing.T,
	daclPresent, ownerDefaulted, groupDefaulted, daclDefaulted bool,
) *windows.SECURITY_DESCRIPTOR {
	t.Helper()
	descriptor, err := windows.NewSecurityDescriptor()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		t.Fatal(err)
	}
	if err := descriptor.SetOwner(owner, ownerDefaulted); err != nil {
		t.Fatal(err)
	}
	group, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		t.Fatal(err)
	}
	if err := descriptor.SetGroup(group, groupDefaulted); err != nil {
		t.Fatal(err)
	}
	if err := descriptor.SetDACL(nil, daclPresent, daclDefaulted); err != nil {
		t.Fatal(err)
	}
	return descriptor
}

func newWindowsFixtureSecurityDescriptorWithDACL(t *testing.T) *windows.SECURITY_DESCRIPTOR {
	t.Helper()
	descriptor := newWindowsFixtureSecurityDescriptor(t, true, false, false, false)
	owner, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		t.Fatal(err)
	}
	var pinner runtime.Pinner
	pinner.Pin(owner)
	defer pinner.Unpin()
	dacl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.ACCESS_MASK(windows.FILE_READ_DATA),
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(owner),
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := descriptor.SetDACL(dacl, true, false); err != nil {
		t.Fatal(err)
	}
	return descriptor
}

func TestSnapshotWindowsFixtureSecurityStateDistinguishesNullAndAbsentDACL(t *testing.T) {
	nullDACL, err := snapshotWindowsFixtureSecurityState(newWindowsFixtureSecurityDescriptor(t, true, true, true, true))
	if err != nil {
		t.Fatalf("snapshot present NULL DACL: %v", err)
	}
	if !nullDACL.daclNil || nullDACL.control&windows.SE_DACL_PRESENT == 0 {
		t.Fatalf("present NULL DACL snapshot = %#v, want nil DACL with SE_DACL_PRESENT", nullDACL)
	}
	if nullDACL.owner != "S-1-5-18" || !nullDACL.ownerPresent || !nullDACL.ownerDefaulted ||
		nullDACL.group != "S-1-5-32-544" || !nullDACL.groupPresent || !nullDACL.groupDefaulted || !nullDACL.daclDefaulted {
		t.Fatalf("snapshot of temporary fixture owner/group/defaulted flags = %#v, want the configured SIDs and defaulted states", nullDACL)
	}

	_, err = snapshotWindowsFixtureSecurityState(newWindowsFixtureSecurityDescriptor(t, false, false, false, false))
	if !errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		t.Fatalf("absent DACL snapshot error = %v, want ERROR_OBJECT_NOT_FOUND", err)
	}
}

func TestWindowsFixtureSecurityStateDifference(t *testing.T) {
	base := windowsFixtureSecurityState{
		owner:        "S-1-5-18",
		ownerPresent: true,
		group:        "S-1-5-32-544",
		groupPresent: true,
		aclRevision:  2,
		aces:         [][]byte{{0x00, 0x02, 0x10}, {0x01, 0x04, 0x20}},
		control:      windows.SE_DACL_PRESENT,
	}
	tests := []struct {
		name        string
		baseControl windows.SECURITY_DESCRIPTOR_CONTROL
		mutate      func(*windowsFixtureSecurityState)
		wantError   bool
	}{
		{name: "same state is accepted"},
		{name: "owner SID", mutate: func(got *windowsFixtureSecurityState) { got.owner = "S-1-5-19" }, wantError: true},
		{name: "owner presence", mutate: func(got *windowsFixtureSecurityState) { got.ownerPresent = false }, wantError: true},
		{name: "owner defaulted field", mutate: func(got *windowsFixtureSecurityState) { got.ownerDefaulted = true }, wantError: true},
		{name: "group SID", mutate: func(got *windowsFixtureSecurityState) { got.group = "S-1-5-20" }, wantError: true},
		{name: "group presence", mutate: func(got *windowsFixtureSecurityState) { got.groupPresent = false }, wantError: true},
		{name: "group defaulted field", mutate: func(got *windowsFixtureSecurityState) { got.groupDefaulted = true }, wantError: true},
		{name: "DACL nil state", mutate: func(got *windowsFixtureSecurityState) { got.daclNil = true }, wantError: true},
		{name: "DACL defaulted field", mutate: func(got *windowsFixtureSecurityState) { got.daclDefaulted = true }, wantError: true},
		{name: "ACL revision", mutate: func(got *windowsFixtureSecurityState) { got.aclRevision++ }, wantError: true},
		{name: "ACE count", mutate: func(got *windowsFixtureSecurityState) { got.aces = got.aces[:1] }, wantError: true},
		{name: "ACE bytes", mutate: func(got *windowsFixtureSecurityState) {
			got.aces = [][]byte{{0x00, 0x02, 0x11}, {0x01, 0x04, 0x20}}
		}, wantError: true},
		{name: "ACE order", mutate: func(got *windowsFixtureSecurityState) {
			got.aces = [][]byte{{0x01, 0x04, 0x20}, {0x00, 0x02, 0x10}}
		}, wantError: true},
		{name: "owner defaulted control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_OWNER_DEFAULTED
		}, wantError: true},
		{name: "group defaulted control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_GROUP_DEFAULTED
		}, wantError: true},
		{name: "DACL present control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control &^= windows.SE_DACL_PRESENT
		}, wantError: true},
		{name: "DACL defaulted control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_DACL_DEFAULTED
		}, wantError: true},
		{name: "auto-inherit request control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_DACL_AUTO_INHERIT_REQ
		}, wantError: true},
		{name: "protected control bit", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_DACL_PROTECTED
		}, wantError: true},
		{name: "protected DACL rejects added auto-inherited marker", baseControl: windows.SE_DACL_PROTECTED, mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_DACL_AUTO_INHERITED
		}, wantError: true},
		{name: "protected DACL rejects removed auto-inherited marker", baseControl: windows.SE_DACL_PROTECTED | windows.SE_DACL_AUTO_INHERITED, mutate: func(got *windowsFixtureSecurityState) {
			got.control &^= windows.SE_DACL_AUTO_INHERITED
		}, wantError: true},
		{name: "unprotected DACL permits added auto-inherited marker", mutate: func(got *windowsFixtureSecurityState) {
			got.control |= windows.SE_DACL_AUTO_INHERITED
		}},
		{name: "unprotected DACL rejects removed auto-inherited marker", baseControl: windows.SE_DACL_AUTO_INHERITED, mutate: func(got *windowsFixtureSecurityState) {
			got.control &^= windows.SE_DACL_AUTO_INHERITED
		}, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want := base
			want.control |= test.baseControl
			got := want
			if test.mutate != nil {
				test.mutate(&got)
			}
			err := want.difference(got)
			if (err != nil) != test.wantError {
				t.Fatalf("security state difference = %v, wantError=%v", err, test.wantError)
			}
		})
	}
}

func TestInstallFixtureDenySymlinkParentACLDoesNotWriteForUnsafeInputs(t *testing.T) {
	readFailure := errors.New("fixture security descriptor read failed")
	tests := []struct {
		name        string
		descriptor  *windows.SECURITY_DESCRIPTOR
		readErr     error
		unavailable bool
	}{
		{name: "missing security descriptor", unavailable: true},
		{
			name:        "present NULL DACL",
			descriptor:  newWindowsFixtureSecurityDescriptor(t, true, false, false, false),
			unavailable: true,
		},
		{
			name:        "absent DACL",
			descriptor:  newWindowsFixtureSecurityDescriptor(t, false, false, false, false),
			unavailable: true,
		},
		{name: "read failure", readErr: readFailure},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			readCalls := 0
			writeCalls := 0
			read := func(string, windows.SE_OBJECT_TYPE, windows.SECURITY_INFORMATION) (*windows.SECURITY_DESCRIPTOR, error) {
				readCalls++
				return test.descriptor, test.readErr
			}
			write := func(string, windows.SE_OBJECT_TYPE, windows.SECURITY_INFORMATION, *windows.SID, *windows.SID, *windows.ACL, *windows.ACL) error {
				writeCalls++
				return nil
			}

			restore, err := installFixtureDenySymlinkParentACLWithSecurityInfo(t, "synthetic fixture", read, write)
			if restore != nil {
				t.Fatal("installer returned a restore function before changing the fixture")
			}
			if readCalls != 1 {
				t.Fatalf("security descriptor reads = %d, want 1", readCalls)
			}
			if writeCalls != 0 {
				t.Fatalf("security descriptor writes = %d, want 0", writeCalls)
			}
			if test.unavailable && !errors.Is(err, errWindowsFixtureACLUnavailable) {
				t.Fatalf("installer error = %v, want fixture ACL unavailable", err)
			}
			if test.readErr != nil {
				if !errors.Is(err, test.readErr) {
					t.Fatalf("installer error = %v, want original read failure", err)
				}
				if errors.Is(err, errWindowsFixtureACLUnavailable) {
					t.Fatalf("read failure was incorrectly treated as fixture ACL unavailability: %v", err)
				}
			}
		})
	}
}

func TestInstallFixtureDenySymlinkParentACLPreservesWriteErrorsAndRetriesCleanup(t *testing.T) {
	applyFailure := errors.New("deny ACL write failed")
	restoreFailure := errors.New("restore ACL write failed")
	descriptor := newWindowsFixtureSecurityDescriptorWithDACL(t)
	writes := 0
	reads := 0
	t.Cleanup(func() {
		if writes != 3 {
			t.Errorf("security descriptor writes after registered cleanup = %d, want 3", writes)
		}
		if reads != 3 {
			t.Errorf("security descriptor reads after registered cleanup = %d, want 3", reads)
		}
	})
	read := func(string, windows.SE_OBJECT_TYPE, windows.SECURITY_INFORMATION) (*windows.SECURITY_DESCRIPTOR, error) {
		reads++
		return descriptor, nil
	}
	write := func(string, windows.SE_OBJECT_TYPE, windows.SECURITY_INFORMATION, *windows.SID, *windows.SID, *windows.ACL, *windows.ACL) error {
		writes++
		switch writes {
		case 1:
			return applyFailure
		case 2:
			return restoreFailure
		default:
			return nil
		}
	}

	restore, err := installFixtureDenySymlinkParentACLWithSecurityInfo(t, "synthetic fixture", read, write)
	if restore != nil {
		t.Fatal("installer returned a restore function after the ACL write failed")
	}
	if !errors.Is(err, applyFailure) || !errors.Is(err, restoreFailure) {
		t.Fatalf("installer error = %v, want both apply and restore errors preserved", err)
	}
	if writes != 2 || reads != 2 {
		t.Fatalf("security descriptor calls before test cleanup = writes %d, reads %d; want 2 each", writes, reads)
	}
}
