// Fork (integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D11/D17). Writes a matrixExport.mjs workbook
// model as an .xlsx file. The ONLY module that reaches exceljs, and only by a dynamic import on the
// export click -- never in the main bundle (matrixExport.test.mjs asserts no static exceljs import
// anywhere in frontend/src). Returns the file as an ArrayBuffer; the component downloads it.

export async function writeWorkbook(model) {
  const mod = await import('exceljs');
  const ExcelJS = mod.default || mod;
  const wb = new ExcelJS.Workbook();
  (model.sheets || []).forEach((s) => {
    const ws = wb.addWorksheet(s.name, {
      views: [{ state: 'frozen', xSplit: s.freeze.xSplit, ySplit: s.freeze.ySplit }],
      properties: { outlineProperties: { summaryRight: s.outline.summaryRight, summaryBelow: s.outline.summaryBelow } },
    });
    // Stage 4 R1: exceljs marks a column / row collapsed when its outlineLevel >= these.
    const levels = s.outlineLevels || { col: 0, row: 0 };
    ws.properties.outlineLevelCol = levels.col;
    ws.properties.outlineLevelRow = levels.row;
    s.columns.forEach((c, i) => {
      const col = ws.getColumn(i + 1);
      col.width = c.width;
      if (c.outlineLevel) col.outlineLevel = c.outlineLevel;
      if (c.hidden) col.hidden = true;
    });
    s.rows.forEach((cells, r) => {
      const row = ws.getRow(r + 1);
      cells.forEach((c, i) => {
        const cell = row.getCell(i + 1);
        cell.value = c.value;
        if (c.numFmt) cell.numFmt = c.numFmt;
        if (c.bold) cell.font = { bold: true };
        if (c.fill) cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: c.fill } };
        // Both header rows (sheet rows 2-3: groups, then the column headers) are centered; the
        // merged ungrouped headers keep Excel's bottom alignment, level with row 3.
        if (r === 1 || r === 2) cell.alignment = { horizontal: 'center', vertical: 'bottom' };
      });
      const p = s.rowProps[r] || {};
      if (p.outlineLevel) row.outlineLevel = p.outlineLevel;
      if (p.hidden) row.hidden = true;
    });
    s.merges.forEach((m) => ws.mergeCells(m.top, m.left, m.bottom, m.right));
  });
  return wb.xlsx.writeBuffer();
}

// downloadFile hands the browser a file to save (the component's click; not used by tests).
export function downloadFile(buffer, fileName) {
  const blob = new Blob([buffer], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
