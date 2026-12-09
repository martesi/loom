"""Exact camera-state assertions shared by the comparison smoke and tests."""


def assert_camera_bits(actual, expected, label):
    actual = tuple(actual)
    expected = tuple(expected)
    if actual != expected:
        raise AssertionError(f"{label} camera bits mismatch: got {actual!r}, want {expected!r}")
