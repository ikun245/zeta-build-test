import base64
import binascii
import os
import plistlib
import re
import sys
import xml.etree.ElementTree as ET
from pathlib import Path
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parent.parent


def main():
    if len(sys.argv) != 2 or sys.argv[1] not in ("android", "ios"):
        raise ValueError("expected platform: android or ios")
    app_id = os.environ.get("APP_ID", "")
    name = os.environ.get("APP_NAME", "")
    url = os.environ.get("APP_URL", "")
    config_url = os.environ.get("CONFIG_URL", "")
    public_key = os.environ.get("CONFIG_PUBLIC_KEY", "")
    if len(app_id) > 255 or not re.fullmatch(r"[A-Za-z][A-Za-z0-9]*(?:\.[A-Za-z][A-Za-z0-9]*)+", app_id):
        raise ValueError("APP_ID must be a reverse-domain identifier, such as com.example.app")
    if (not name.strip() or len(name) > 80
            or any(ord(char) < 32 or 0xD800 <= ord(char) <= 0xDFFF for char in name)):
        raise ValueError("APP_NAME must contain 1-80 printable characters")
    def check_url(value, label):
        try:
            parsed = urlsplit(value)
            port = parsed.port
        except ValueError as exc:
            raise ValueError(f"{label} must be a valid HTTPS URL") from exc
        if (parsed.scheme != "https" or not parsed.hostname or parsed.username is not None
                or parsed.password is not None or "\\" in value
                or any(char.isspace() or ord(char) < 32 for char in value)
                or (port is not None and not 1 <= port <= 65535)):
            raise ValueError(f"{label} must be a valid HTTPS URL without credentials or whitespace")

    check_url(url, "APP_URL")
    if bool(config_url) != bool(public_key):
        raise ValueError("CONFIG_URL and CONFIG_PUBLIC_KEY must be supplied together")
    if config_url:
        check_url(config_url, "CONFIG_URL")
        try:
            decoded = base64.b64decode(public_key, validate=True)
        except (ValueError, binascii.Error) as exc:
            raise ValueError("CONFIG_PUBLIC_KEY must be a base64-encoded 32-byte Ed25519 key") from exc
        if len(decoded) != 32:
            raise ValueError("CONFIG_PUBLIC_KEY must be a base64-encoded 32-byte Ed25519 key")

    if sys.argv[1] == "android":
        def android_string(value):
            value = value.replace("\\", "\\\\").replace("'", "\\'").replace('"', '\\"')
            if value.startswith(("@", "?")):
                value = "\\" + value
            return value

        resources = ET.Element("resources")
        ET.SubElement(resources, "string", name="app_name", formatted="false").text = android_string(name)
        ET.SubElement(resources, "string", name="app_url", translatable="false", formatted="false").text = android_string(url)
        ET.SubElement(resources, "string", name="config_url", translatable="false", formatted="false").text = android_string(config_url)
        ET.SubElement(resources, "string", name="config_public_key", translatable="false", formatted="false").text = android_string(public_key)
        path = ROOT / "android" / "app" / "src" / "main" / "res" / "values" / "generated.xml"
        path.parent.mkdir(parents=True, exist_ok=True)
        ET.ElementTree(resources).write(path, encoding="utf-8", xml_declaration=True)
    else:
        info = {
            "CFBundleDevelopmentRegion": "$(DEVELOPMENT_LANGUAGE)",
            "CFBundleDisplayName": name,
            "CFBundleExecutable": "$(EXECUTABLE_NAME)",
            "CFBundleIdentifier": "$(PRODUCT_BUNDLE_IDENTIFIER)",
            "CFBundleInfoDictionaryVersion": "6.0",
            "CFBundleName": "$(PRODUCT_NAME)",
            "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": "1.0",
            "CFBundleVersion": "1",
            "LSRequiresIPhoneOS": True,
            "UILaunchScreen": {},
            "ZetaWebURL": url,
            "ZetaConfigURL": config_url,
            "ZetaPublicKey": public_key,
        }
        with (ROOT / "ios" / "ZetaShell" / "Info.plist").open("wb") as file:
            plistlib.dump(info, file)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as exc:
        print(f"Configuration error: {exc}", file=sys.stderr)
        sys.exit(1)
