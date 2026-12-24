"""Explicit urgent delivery changes timing policy, never publication identity."""
import copy
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).parent))
import release
import release_ios


class UrgentReleaseTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        (self.root / 'mobile').mkdir()
        (self.root / 'go.mod').write_text('module github.com/example/app\n')
        release.write_json(self.root / 'mobile/package.json', {'version': '1.2.3'})
        self.ledger = self.root / 'delivery.json'
        self.delivery = {'active_issue': None,
            'issues': {'1': {'macos': 'pending', 'android': 'pending', 'ios': 'pending', 'server': 'not_required'}},
            'pending_new_batch': {
            'version': '1.2.3', 'source_sha': 'sha', 'issues': [1],
            'qualified_for_new_release': False, 'version_locked': False,
            'finalized_workset': {'source_sha': 'sha', 'issues': [1],
                'platforms_to_release': ['android', 'ios']}}}
        self.report = {'resume_allocated_version': False, 'main_sha': 'sha',
            'batch_version': '1.2.3', 'version_locked': False,
            'unallocated_issues': [1], 'platforms_to_release': ['android', 'ios']}
        self.dirty, self.main, self.tag, self.remote_version = '', 'sha', '', 'v1.2.2'
        self.remote_draft = False
        environment = patch.dict(os.environ, {'DELIVERY_STATE': str(self.ledger),
                                              'ZWAI_HOME': str(self.root)})
        environment.start()
        self.addCleanup(environment.stop)
        runner = patch.object(release, 'run', side_effect=self.command)
        self.run = runner.start()
        self.addCleanup(runner.stop)
        self.save()

    def save(self):
        release.write_json(self.ledger, self.delivery)

    def command(self, args, **kwargs):
        if args[0] == sys.executable:
            return json.dumps(self.report)
        if args[:2] == ['gh', 'repo']:
            return 'example/app'
        if args[0] == 'gh':
            return json.dumps([[{'tag_name': self.remote_version, 'draft': self.remote_draft}]])
        if args[1:3] == ['status', '--porcelain']:
            return self.dirty
        if args[1] == 'rev-parse':
            return self.main if args[-1] == 'origin/main' else 'sha'
        if args[1] == 'ls-remote':
            return self.tag
        return ''

    def preflight(self, reason=None):
        return release.source_preflight(self.root, '1.2.3', ('android', 'ios'),
                                        urgent_reason=reason)

    def test_direct_platform_batch_keeps_source_and_workset_gates(self):
        batch = self.delivery['pending_new_batch']
        batch.update(issues=[], additional_platforms={'linux': {'source_shas': ['sha'], 'status': 'pending'}})
        batch['finalized_workset'].update(issues=[], platforms_to_release=['linux'])
        self.report.update(unallocated_issues=[], platforms_to_release=['linux'])
        self.save()
        self.assertEqual(release.source_preflight(self.root, '1.2.3', ('linux',),
                         urgent_reason='direct user release'), 'sha')
        batch['finalized_workset']['platforms_to_release'] = []
        self.save()
        with self.assertRaisesRegex(ValueError, 'finalized workset'):
            release.source_preflight(self.root, '1.2.3', ('linux',), urgent_reason='direct user release')

    def test_explicit_reason_accepts_an_allocated_batch_below_aggregation_threshold(self):
        with self.assertRaisesRegex(ValueError, 'allocated batch'):
            self.preflight()
        self.assertEqual(self.preflight('urgent user-requested delivery'), 'sha')
        self.assertEqual(release.read_json(self.ledger), self.delivery)

    def test_blank_reason_is_rejected_before_external_checks(self):
        for reason in ('', ' \t\n'):
            with self.subTest(reason=reason), self.assertRaisesRegex(ValueError, 'reason'):
                self.preflight(reason)
        self.run.assert_not_called()

    def test_urgent_delivery_keeps_source_identity_and_complete_workset_gates(self):
        base_delivery, base_report = copy.deepcopy(self.delivery), copy.deepcopy(self.report)
        mutations = [
            lambda: setattr(self, 'dirty', ' M tracked'),
            lambda: setattr(self, 'main', 'other'),
            lambda: setattr(self, 'tag', 'other\trefs/tags/v1.2.3'),
            lambda: self.delivery['pending_new_batch'].update(source_sha='other'),
            lambda: self.delivery['pending_new_batch'].update(issues=[]),
            lambda: self.report.update(main_sha='other'),
            lambda: self.report.update(unallocated_issues=[1, 2]),
            lambda: self.report.update(platforms_to_release=['android']),
            lambda: self.report.update(batch_version='1.2.2'),
            lambda: self.report.update(version_locked=True),
            lambda: self.delivery.update(active_issue=67),
            lambda: self.delivery['pending_new_batch']['finalized_workset'].update(source_sha='other'),
            lambda: self.delivery['pending_new_batch']['finalized_workset'].update(issues=[2]),
            lambda: self.delivery['pending_new_batch']['finalized_workset'].update(platforms_to_release=['android']),
            lambda: self.delivery['pending_new_batch']['finalized_workset'].update(active_issue=67),
            lambda: setattr(self, 'remote_version', 'v1.2.3'),
        ]
        for number, mutate in enumerate(mutations):
            self.delivery, self.report = copy.deepcopy(base_delivery), copy.deepcopy(base_report)
            self.dirty, self.main, self.tag, self.remote_version = '', 'sha', '', 'v1.2.2'
            mutate()
            self.save()
            with self.subTest(gate=number), self.assertRaises(ValueError):
                self.preflight('urgent user-requested delivery')

    def test_driver_records_and_passes_the_current_reason_to_each_publisher(self):
        path = self.root / 'state.json'
        with patch.object(release, 'source_preflight', return_value='sha') as source, \
             patch.object(release, 'verify_latest_download', return_value=None), \
             patch.object(release, 'github_platform', return_value={'status': 'published'}) as github, \
             patch.object(release, 'release_notes'), patch.object(release_ios, 'IOSRelease') as ios:
            ios.return_value.publish.return_value = {'status': 'published'}
            self.assertEqual(release.execute(self.root, '1.2.3', 'all', path,
                                            urgent_reason='  urgent user request  '), 0)
            self.assertEqual(source.call_args.kwargs['urgent_reason'], 'urgent user request')
            self.assertTrue(all(call.kwargs['urgent_reason'] == 'urgent user request'
                                for call in github.call_args_list))
            self.assertEqual(ios.call_args.kwargs['urgent_reason'], 'urgent user request')
        self.assertEqual(release.read_json(path)['urgent_reason'], 'urgent user request')

    def test_macos_preflight_reports_host_pressure_without_waiting_or_rejecting_verified_assets(self):
        path = self.root / 'state.json'
        with patch.object(release, 'source_preflight', return_value='sha'), \
             patch.object(release.os, 'cpu_count', return_value=4), \
             patch.object(release.os, 'getloadavg', return_value=(9, 1, 1)) as sample, \
             patch('builtins.print') as printed:
            self.assertEqual(release.execute(self.root, '1.2.3', 'macos', path, check=True), 0)
            text = '\n'.join(call.args[0] for call in printed.call_args_list)
            self.assertIn('host load 9.00 exceeds 8', text)
            self.assertIn('preflight_passed', text)
            self.assertEqual(release.execute(self.root, '1.2.3', 'android', path, check=True), 0)
            sample.assert_called_once()
            sample.side_effect = OSError('unavailable')
            self.assertEqual(release.execute(self.root, '1.2.3', 'macos', path, check=True), 0)
            self.assertIn('host load unavailable', '\n'.join(call.args[0] for call in printed.call_args_list))
            self.assertFalse(path.exists())

    def test_check_probes_github_once_per_invocation_and_keeps_ios_independent(self):
        path = self.root / 'state.json'
        self.delivery['issues']['1'].update(windows='pending', linux='pending')
        self.save()
        with patch.object(release, 'source_preflight', return_value='sha'), \
             patch.object(release_ios, 'IOSRelease') as ios, patch('builtins.print') as printed:
            ios.return_value.publish.return_value = {'status': 'preflight_passed'}
            self.run.side_effect = RuntimeError('gh unavailable')
            self.assertEqual(release.execute(self.root, '1.2.3', 'all', path, check=True), 1)
            self.run.assert_called_once_with(['go', 'run', './internal/release/cmd', '-version', '1.2.3', '-check'],
                                            cwd=self.root)
            ios.return_value.publish.assert_called_once_with(check=True)
            messages = [call.args[0] for call in printed.call_args_list]
            for platform in ('macos', 'android', 'windows', 'linux'):
                self.assertIn(platform + ': gh unavailable', messages)
            self.run.side_effect = self.command
            self.assertEqual(release.execute(self.root, '1.2.3', 'all', path, check=True), 0)
            self.assertEqual(self.run.call_count, 2)
            self.assertEqual(release.execute(self.root, '1.2.3', 'ios', path, check=True), 0)
            self.assertEqual(self.run.call_count, 2)
            self.assertFalse(path.exists())

    def test_first_publication_requires_the_full_model_check_even_when_urgent(self):
        receipt = self.root / 'state.json'
        command = [sys.executable, '-B', '-u', 'tools/model_check.py', '--fetch']
        failure = subprocess.CalledProcessError(1, command)
        with patch.object(release.subprocess, 'run', side_effect=failure) as model, \
             patch.object(release, 'github_platform') as publish:
            with self.assertRaisesRegex(ValueError, 'model-check'):
                release.execute(self.root, '1.2.3', 'android', receipt, urgent_reason='urgent release')
            model.assert_called_once_with(command, cwd=self.root, check=True)
            publish.assert_not_called()
        self.assertFalse(receipt.exists())

    def test_successful_check_of_the_candidate_admits_first_publication(self):
        receipt = self.root / 'state.json'
        with patch.object(release.subprocess, 'run') as model, patch.object(release, 'github_platform') as publish, \
             patch.object(release, 'verify_latest_download', return_value=None), patch.object(release, 'record_installer'), patch.object(release, 'release_notes'):
            def publish_after_model_check(*args, **kwargs):
                self.assertTrue(model.called, 'publication reached before the full TLC run')
                return {'status': 'published'}

            publish.side_effect = publish_after_model_check
            self.assertEqual(release.execute(self.root, '1.2.3', 'android', receipt,
                                             urgent_reason='urgent release'), 0)
            model.assert_called_once_with([sys.executable, '-B', '-u', 'tools/model_check.py', '--fetch'],
                                          cwd=self.root, check=True)

    def test_source_edited_during_the_model_run_cannot_publish(self):
        def dirty_checkout(*args, **kwargs):
            self.dirty = ' M models/protocol.tla'

        with patch.object(release.subprocess, 'run', side_effect=dirty_checkout), \
             patch.object(release, 'github_platform') as publish:
            with self.assertRaisesRegex(ValueError, 'source changed during model-check'):
                release.execute(self.root, '1.2.3', 'android', self.root / 'state.json', urgent_reason='urgent release')
            publish.assert_not_called()

    def test_tag_or_draft_cannot_skip_the_check_but_public_release_can_resume(self):
        self.tag = 'sha\trefs/tags/v1.2.3'
        for version, draft, calls in [('v1.2.2', False, 1), ('v1.2.3', True, 1), ('v1.2.3', False, 0)]:
            self.remote_version, self.remote_draft = version, draft
            with self.subTest(version=version, draft=draft), patch.object(release.subprocess, 'run') as model:
                self.assertEqual(release.source_preflight(self.root, '1.2.3', ('android',),
                                                         require_model_check=True), 'sha')
                self.assertEqual(model.call_count, calls)

    def test_release_check_does_not_start_a_full_model_run(self):
        with patch.object(release.subprocess, 'run') as model:
            self.assertEqual(release.execute(self.root, '1.2.3', 'android', self.root / 'state.json',
                                            check=True, urgent_reason='urgent release'), 0)
            model.assert_not_called()

    def test_installer_publication_rechecks_source_with_the_current_reason(self):
        artifact = self.root / 'bin/zwai-1.2.3-android.apk'
        artifact.parent.mkdir()
        artifact.write_bytes(b'accepted installer')
        self.delivery['pending_new_batch']['release_android_validation'] = {
            'status': 'passed', 'source_sha': 'sha', 'version': '1.2.3',
            'asset_name': artifact.name, 'asset_sha256': release.sha256(artifact),
        }
        self.save()
        with patch.object(release, 'source_preflight', return_value='sha') as source:
            release.github_platform(self.root, '1.2.3', 'sha', 'android', {},
                                    urgent_reason='urgent user request')
        source.assert_called_once_with(self.root, '1.2.3', ('android',), urgent_reason='urgent user request')

    def test_retained_reason_does_not_authorize_another_urgent_attempt(self):
        path = self.root / 'state.json'
        release.write_json(path, {'version': '1.2.3', 'source_sha': 'sha', 'urgent_reason': 'earlier request'})
        with self.assertRaisesRegex(ValueError, 'allocated batch'):
            release.execute(self.root, '1.2.3', 'android', path)

    def test_urgent_check_does_not_write_and_native_wait_still_blocks_upload(self):
        path = self.root / 'state.json'
        self.delivery['issues'] = {'1': {'android': 'pending_native_device_acceptance'}}
        self.save()
        with patch.object(release, 'source_preflight', return_value='sha'), \
             patch.object(release, 'release_notes'), patch.object(release, 'github_platform') as publish:
            self.assertEqual(release.execute(self.root, '1.2.3', 'android', path,
                                            urgent_reason='urgent user request'), 1)
            publish.assert_not_called()
        self.assertEqual(release.read_json(path)['urgent_reason'], 'urgent user request')
        path.unlink()
        with patch.object(release, 'source_preflight', return_value='sha'):
            self.assertEqual(release.execute(self.root, '1.2.3', 'android', path, True,
                                            urgent_reason='urgent user request'), 0)
        self.assertFalse(path.exists())

    def test_cli_forwards_explicit_reason_and_refuses_blank(self):
        argv = ['release', '--version', '1.2.3', '--urgent-reason', '  urgent user request  ', '--check']
        with patch.object(sys, 'argv', argv), patch.object(release, 'execute', return_value=0) as execute:
            self.assertEqual(release.main(), 0)
            self.assertEqual(execute.call_args.kwargs['urgent_reason'], 'urgent user request')
        with patch.object(sys, 'argv', argv[:-3] + ['--urgent-reason', ' ']), \
             patch.object(release, 'execute') as execute, self.assertRaises(SystemExit):
            release.main()
        execute.assert_not_called()


if __name__ == '__main__':
    unittest.main()
