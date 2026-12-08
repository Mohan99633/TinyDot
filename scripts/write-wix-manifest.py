"""Describe the staged TinyDot files to WiX."""

import hashlib
from pathlib import Path
import re
import sys
import xml.etree.ElementTree as xml


def stable_id(kind, relative):
    return kind + hashlib.sha256(relative.as_posix().encode("utf-8")).hexdigest()[:32]


def add_payload(parent, directory, root, feature):
    for path in sorted(directory.iterdir()):
        relative = path.relative_to(root)
        if path.is_dir():
            node = xml.SubElement(parent, "Directory", Id=stable_id("D", relative), Name=path.name)
            add_payload(node, path, root, feature)
        else:
            component_id = stable_id("C", relative)
            component = xml.SubElement(parent, "Component", Id=component_id, Guid="*")
            xml.SubElement(component, "File", Id=stable_id("F", relative), Source=str(path), KeyPath="yes")
            xml.SubElement(feature, "ComponentRef", Id=component_id)


def write_manifest(version, payload, output):
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("Expected a three-component Windows installer version")
    if any(value > limit for value, limit in zip(map(int, version.split(".")), (255, 255, 65535))):
        raise ValueError("Windows installer version exceeds MSI limits")
    if not (payload / "tinydot.exe").is_file():
        raise ValueError("Expected tinydot.exe in the installer payload")
    wix = xml.Element("Wix", xmlns="http://wixtoolset.org/schemas/v4/wxs")
    package = xml.SubElement(wix, "Package", Name="TinyDot", Manufacturer="TinyDot", Version=version,
                             UpgradeCode="1CD7659E-7AEF-4E50-9B79-4D0DE97FCFAA", Scope="perMachine")
    xml.SubElement(package, "MajorUpgrade", DowngradeErrorMessage="A newer version of TinyDot is installed.")
    xml.SubElement(package, "MediaTemplate", EmbedCab="yes")
    program_files = xml.SubElement(package, "StandardDirectory", Id="ProgramFiles64Folder")
    install = xml.SubElement(program_files, "Directory", Id="INSTALLFOLDER", Name="TinyDot")
    feature = xml.SubElement(package, "Feature", Id="TinyDotRuntime", Title="TinyDot runtime", Level="1")
    add_payload(install, payload, payload, feature)
    xml.indent(wix)
    xml.ElementTree(wix).write(output, encoding="utf-8", xml_declaration=True)


if __name__ == "__main__":
    version, directory, output = sys.argv[1:]
    write_manifest(version, Path(directory).resolve(), Path(output))
