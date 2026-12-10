"""Generate shipping OOXML effect templates using the pptx-animation skill scripts.

Development only. No Python, skill installation, or oracle package is used at runtime.
"""
import argparse
import json
from pathlib import Path
import subprocess
import sys
import xml.etree.ElementTree as ET

P = 'http://schemas.openxmlformats.org/presentationml/2006/main'
ET.register_namespace('p', P)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--skill', type=Path, required=True)
    args = parser.parse_args()
    scripts = args.skill / 'scripts'
    templates = {}
    for effect in ['fade-in', 'wipe-in', 'spin', 'fade-out', 'wipe-out']:
        for direction in (['left', 'right', 'up', 'down'] if effect.startswith('wipe') else ['']):
            script = 'emit_compound.py' if effect == 'spin' else 'emit_exit.py' if effect.endswith('out') else 'emit_entrance.py'
            command = [sys.executable, str(scripts / script), '--shape', '9999', '--duration', '1234', '--delay', '987', '--par-id', '100']
            if effect == 'spin':
                command += ['--behaviors', json.dumps([{'name':'rotate','tokens':{'BEHAVIOR_ID':101,'ROTATION_BY':'21600000'}}])]
            else:
                command += ['--filter', f'wipe({direction})' if direction else 'fade', '--set-behavior-id', '101', '--effect-behavior-id', '102']
            if effect == 'spin':
                # Use the skill's preset-specific slot so the effect remains named/editable
                # in native animation panes; WPS drops a compound without preset metadata.
                from svg2ooxml.drawingml.animation.oracle import default_oracle
                from lxml import etree
                xml = etree.tostring(default_oracle().instantiate('emph/rotate', shape_id='9999', par_id=100,
                    duration_ms=1234, delay_ms=987, BEHAVIOR_ID=101, ROTATION_BY='21600000', INNER_FILL='hold'), encoding='unicode')
            else:
                xml = subprocess.check_output(command, text=True, encoding='utf-8')
            # Apply the skill's dead-path checker before parameterizing its output.
            subprocess.run([sys.executable, str(scripts / 'validate.py')], input=xml, text=True, encoding='utf-8', check=True, capture_output=True)
            root = ET.fromstring(xml)
            id_count = 0
            for el in root.iter():
                for attr in list(el.attrib):
                    if attr.startswith('{http://svg2ooxml.dev/'):
                        del el.attrib[attr]
                if el.tag == f'{{{P}}}cTn':
                    el.set('id', '{{ID_' + str(id_count) + '}}')
                    id_count += 1
                    if el.get('dur') == '1234': el.set('dur', '{{DURATION}}')
                    if el.get('grpId'):
                        el.set('grpId', '{{ID_0}}')
                        el.set('nodeType', '{{NODE_TYPE}}')
                if el.get('spid'): el.set('spid', '{{SHAPE}}')
                if el.get('delay') == '987': el.set('delay', '{{DELAY}}')
                if el.get('delay') == '1233': el.set('delay', '{{END}}')
            key = effect + (':' + direction if direction else '')
            templates[key] = {'xml':ET.tostring(root, encoding='unicode'), 'idCount':id_count}
    target = Path(__file__).resolve().parents[1] / 'frontend/src/export-pptx/animation-templates.json'
    target.write_text(json.dumps(templates, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    target.with_name('animation-templates.LICENSE').write_text((args.skill / 'LICENSE').read_text(encoding='utf-8'), encoding='utf-8')
    print(f'Generated {len(templates)} oracle effect templates: {target}')


if __name__ == '__main__':
    main()
