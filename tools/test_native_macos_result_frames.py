from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import native_macos_smoke as smoke


class ResultFrames(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.now = 0
        self.context = dict(evidence=Path(temp.name), app_pid=14)
        self.window = dict(window_id=5, window_owner_pid=14)
        self.deadline = smoke.Deadline(5, clock=lambda: self.now)

    def advance(self, seconds):
        self.now += seconds

    def test_changed_frames_wait_for_fresh_pair_then_single_result_read(self):
        with patch.object(smoke.time, 'sleep', self.advance), \
                patch.object(smoke, 'result_frame', side_effect=['a','b','b']) as frame, \
                patch.object(smoke, 'wait_window', side_effect=RuntimeError('AX refused')) as read:
            with self.assertRaisesRegex(RuntimeError, "AX refused"):
                smoke.rendered_result(self.context, self.deadline, self.window, "expected")
            self.assertEqual(frame.call_count, 3)
            read.assert_called_once_with(self.context, self.deadline, expected="expected")
            self.assertEqual(self.deadline.ends, 5)

    def test_busy_display_does_not_replace_actual_assertion(self):
        with patch.object(smoke.time, 'sleep', self.advance), \
                patch.object(smoke, 'result_frame', side_effect=list("abcdefg")), \
                patch.object(smoke, 'wait_window', return_value="observed") as read:
            self.assertEqual(smoke.rendered_result(self.context, self.deadline, self.window, "expected"), "observed")
            read.assert_called_once()

    def test_expired_deadline_or_wrong_owner_never_reaches_ax(self):
        with patch.object(smoke, 'wait_window') as read:
            with self.assertRaises(RuntimeError):
                smoke.rendered_result(self.context, self.deadline, dict(self.window, window_owner_pid=15), "expected")
            self.now = 6
            with self.assertRaises(TimeoutError):
                smoke.rendered_result(self.context, self.deadline, self.window, "expected")
            read.assert_not_called()

    def test_real_frame_decoder_and_private_receipt(self):
        import base64
        import subprocess
        import json
        def capture(argv, **kwargs):
            Path(argv[-1]).write_bytes(base64.b64decode(
                'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII='))
            return subprocess.CompletedProcess(argv, 0, "", "")
        with patch.object(smoke, 'assert_process'), patch.object(smoke.subprocess, 'run', side_effect=capture), \
                patch.object(smoke.time, 'sleep', self.advance), patch.object(smoke, 'wait_window') as read:
            smoke.rendered_result(self.context, self.deadline, self.window, 'fragment')
            read.assert_called_once()
        folder = self.context['evidence']
        report = json.loads((folder / 'smoke-result-frames.json').read_bytes())
        self.assertTrue(report['stable'])
        self.assertEqual(len(report['samples']), 2)
        self.assertEqual((folder / 'smoke-result-frame-01.png').stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.context['native_call_count'], 2)
