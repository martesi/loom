"""Regression tests for exact camera restoration checks."""

import struct
import unittest

from camera_validation import assert_camera_bits


def camera_bits(x, y, zoom):
    return tuple(
        f"{struct.unpack('!I', struct.pack('!f', value))[0]:08x}"
        for value in (x, y, zoom)
    )


class CameraValidationTests(unittest.TestCase):
    def test_accepts_exact_inverse_restore(self):
        initial = camera_bits(36.0, 52.0, 0.05)
        assert_camera_bits(initial, initial, "inverse restore")

    def test_rejects_small_drift_in_inverse_restore(self):
        initial = camera_bits(36.0, 52.0, 0.05)
        drifted_inverse = camera_bits(36.0001, 52.0, 0.05)
        with self.assertRaisesRegex(AssertionError, "inverse restore camera bits mismatch"):
            assert_camera_bits(drifted_inverse, initial, "inverse restore")


if __name__ == "__main__":
    unittest.main()
