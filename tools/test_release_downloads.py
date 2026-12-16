import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import release


class DownloadTests(unittest.TestCase):
    def test_unresolvable_upload_cannot_complete_delivery(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            result = {'status': 'published', 'digests': {'zwai-1.2.3-android.apk': 'a'*64}}
            with patch.object(release, 'source_preflight', return_value='sha'), \
                 patch.object(release, 'github_platform', return_value=result), \
                 patch.object(release, 'record_installer') as record, \
                 patch.object(release, 'release_notes'), patch.object(release, 'run', return_value='[]'):
                self.assertEqual(release.execute(root, '1.2.3', 'android', root / 'state.json'), 1)
                record.assert_not_called()

    def test_platform_resolution(self):
        for suffix in ('android.apk', 'darwin-arm64.zip'):
            name = 'zwai-1.2.3-' + suffix
            asset = dict(name=name, state='uploaded', digest='sha256:' + 'a'*64)
            rows = [dict(tag_name='v1.2.4', assets=[]),
                    dict(tag_name='v1.2.3', assets=[asset])]
            with patch.object(release, 'run', side_effect=lambda *a, **kw: json.dumps(rows)):
                self.assertEqual(release.verify_latest_download('1.2.3', {name:'a'*64}), name)
                with self.assertRaises(ValueError):
                    release.verify_latest_download('1.2.3', {name:'b'*64})
                rows[0]['assets'] = [dict(asset, name='zwai-1.2.4-' + suffix)]
                with self.assertRaises(ValueError):
                    release.verify_latest_download('1.2.3', {name:'a'*64})
                rows[0]['prerelease'] = True
                self.assertEqual(release.verify_latest_download('1.2.3', {name:'a'*64}), name)
