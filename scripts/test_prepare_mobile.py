import base64
import os
import plistlib
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path
from unittest.mock import patch

import prepare_mobile


class PrepareMobileTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        (self.root / "ios" / "ZetaShell").mkdir(parents=True)
        self.env = {
            "APP_ID": "com.example.app",
            "APP_NAME": "Alice's & Example",
            "APP_URL": "https://example.com/path?a=1&b=2",
            "CONFIG_URL": "https://config.example",
            "CONFIG_PUBLIC_KEY": base64.b64encode(bytes(32)).decode(),
        }

    def prepare(self, platform, env):
        with patch.object(prepare_mobile, "ROOT", self.root), \
                patch.object(sys, "argv", ["prepare_mobile.py", platform]), \
                patch.dict(os.environ, env, clear=True):
            prepare_mobile.main()

    def test_android_escapes_resources(self):
        self.prepare("android", self.env)
        path = self.root / "android" / "app" / "src" / "main" / "res" / "values" / "generated.xml"
        strings = {element.attrib["name"]: element.text for element in ET.parse(path).getroot()}
        self.assertEqual(strings["app_name"], r"Alice\'s & Example")
        self.assertEqual(strings["app_url"], self.env["APP_URL"])

    def test_ios_preserves_configuration(self):
        self.prepare("ios", self.env)
        with (self.root / "ios" / "ZetaShell" / "Info.plist").open("rb") as file:
            info = plistlib.load(file)
        self.assertEqual(info["CFBundleDisplayName"], self.env["APP_NAME"])
        self.assertEqual(info["ZetaWebURL"], self.env["APP_URL"])
        self.assertEqual(info["ZetaAppId"], self.env["APP_ID"])

    def test_invalid_configuration_rejected(self):
        for key, value in (("APP_ID", "../wrong"), ("APP_NAME", ""), ("APP_URL", "http://example.com"),
                           ("APP_URL", "https://user:pass@example.com"), ("APP_URL", "https://example.com:99999")):
            with self.subTest(key=key, value=value):
                with self.assertRaises(ValueError):
                    self.prepare("android", {**self.env, key: value})

    def test_signed_configuration(self):
        settings = self.env
        self.prepare("ios", settings)
        with (self.root / "ios" / "ZetaShell" / "Info.plist").open("rb") as file:
            info = plistlib.load(file)
        self.assertEqual(info["ZetaConfigURL"], settings["CONFIG_URL"])
        self.assertEqual(info["ZetaPublicKey"], settings["CONFIG_PUBLIC_KEY"])
        for invalid in (
            {**self.env, "CONFIG_URL": ""},
            {**settings, "CONFIG_PUBLIC_KEY": "invalid"},
            {**settings, "CONFIG_URL": "http://config.example"},
            {**settings, "CONFIG_PUBLIC_KEY": base64.b64encode(bytes(31)).decode()},
        ):
            with self.assertRaises(ValueError):
                self.prepare("android", invalid)


if __name__ == "__main__":
    unittest.main()
