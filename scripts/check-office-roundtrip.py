"""Check the synthetic native fixture after actual WPS editing and saving.

Package checks corroborate native application records; they do not prove visual quality.
"""
import hashlib
import io
import json
import posixpath
import sys
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

NS = {
    'c': 'http://schemas.openxmlformats.org/drawingml/2006/chart',
    'r': 'http://schemas.openxmlformats.org/officeDocument/2006/relationships',
    'p': 'http://schemas.openxmlformats.org/package/2006/relationships',
    's': 'http://schemas.openxmlformats.org/spreadsheetml/2006/main',
    'a': 'http://schemas.openxmlformats.org/drawingml/2006/main',
}


def chart_values(file):
    result = {}
    with zipfile.ZipFile(file) as package:
        for name in package.namelist():
            if not (name.startswith('ppt/charts/chart') and name.endswith('.xml') and '/_rels/' not in name):
                continue
            root = ET.fromstring(package.read(name))
            kind = 'column' if root.find('.//c:barChart', NS) is not None else 'line' if root.find('.//c:lineChart', NS) is not None else 'unsupported'
            assert kind in ('column', 'line') and kind not in result, 'Unexpected synthetic chart set'
            cached = [float(node.text) for node in root.findall('.//c:ser/c:val/c:numRef/c:numCache/c:pt/c:v', NS)]
            external = root.find('c:externalData', NS)
            assert external is not None, 'Embedded chart source missing'
            relation_id = external.attrib['{' + NS['r'] + '}id']
            relations_name = posixpath.join(posixpath.dirname(name), '_rels', posixpath.basename(name) + '.rels')
            relations = ET.fromstring(package.read(relations_name))
            matches = [item for item in relations if item.attrib.get('Id') == relation_id]
            assert len(matches) == 1 and matches[0].attrib.get('TargetMode') != 'External', 'Expected embedded workbook'
            target = posixpath.normpath(posixpath.join(posixpath.dirname(name), matches[0].attrib['Target']))
            assert target.startswith('ppt/embeddings/') and target.endswith('.xlsx'), 'Unexpected workbook target'
            with zipfile.ZipFile(io.BytesIO(package.read(target))) as workbook:
                sheet = ET.fromstring(workbook.read('xl/worksheets/sheet1.xml'))
                cells = {cell.attrib['r']: cell.findtext('s:v', namespaces=NS) for cell in sheet.findall('.//s:sheetData/s:row/s:c', NS)}
                source = [float(cells['B' + str(row)]) for row in range(2, 5)]
            result[kind] = {'chart': name, 'workbook': target, 'cachedValues': cached, 'sourceValues': source}
    assert set(result) == {'column', 'line'}, 'Both chart types must be present'
    return result


def main():
    original, edited, output = map(Path, sys.argv[1:4])
    before, after = chart_values(original), chart_values(edited)
    for kind, expected in [('column', 13), ('line', 17)]:
        assert before[kind]['sourceValues'] == before[kind]['cachedValues'] == [4, 7, 5], 'Unexpected baseline'
        assert after[kind]['sourceValues'] == after[kind]['cachedValues'] == [expected, 7, 5], 'Saved source/cache mismatch: ' + kind
    with zipfile.ZipFile(edited) as package:
        table = ET.fromstring(package.read('ppt/slides/slide2.xml')).find('.//a:tbl', NS)
        assert table is not None and '37' in [node.text for node in table.findall('.//a:t', NS)], 'Edited table value missing'
    report = {
        'original': str(original.resolve()), 'edited': str(edited.resolve()),
        'editedSHA256': hashlib.sha256(edited.read_bytes()).hexdigest(),
        'chartsBefore': before, 'chartsAfter': after, 'tableValue': '37',
        'structure': 'passed', 'nativeVisual': 'unchecked',
    }
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    print(json.dumps({'structure': 'passed', 'report': str(output.resolve())}, ensure_ascii=False))


if __name__ == '__main__':
    main()
