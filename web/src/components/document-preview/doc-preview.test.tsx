/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import request from '@/utils/request';
import { render, screen, waitFor } from '@testing-library/react';
import { DocPreviewer } from './doc-preview';
import { locateDocxSource } from './docx-source-locate';

const mockImportDocxFile = jest.fn().mockResolvedValue(undefined);
let mockEditorImportDocxFile = mockImportDocxFile;

jest.mock('@/utils/request', () => ({
  __esModule: true,
  default: jest.fn(),
}));

jest.mock('@/components/ui/message', () => ({
  __esModule: true,
  default: { error: jest.fn() },
}));

jest.mock('@/components/ui/spin', () => ({
  Spin: () => <div data-testid="spin" />,
}));

jest.mock('./hooks', () => ({
  isZipLikeBlob: jest.fn().mockResolvedValue(true),
  useDocumentResizeObserver: () => ({
    containerWidth: 800,
    setContainerRef: jest.fn(),
  }),
  useDocxPreviewZoom: () => ({
    zoomScale: 100,
    minZoom: 50,
    maxZoom: 200,
    handleZoomIn: jest.fn(),
    handleZoomOut: jest.fn(),
  }),
}));

jest.mock('@extend-ai/react-docx', () => ({
  DocxEditorViewer: ({
    pageVirtualization,
  }: {
    pageVirtualization?: { enabled?: boolean };
  }) => (
    <div
      data-testid="docx-viewer"
      data-page-virtualization={JSON.stringify(pageVirtualization)}
    >
      <p data-docx-paragraph-host="true">
        <span>Token 服务</span>
        <span>建设与预算</span>
      </p>
    </div>
  ),
  useDocxEditor: () => ({
    importDocxFile: mockEditorImportDocxFile,
    status: 'ready',
    totalPages: 2,
  }),
  useDocxPageLayout: () => ({ layout: { pageWidthPx: 800 } }),
  parseDocx: jest.fn(),
  packageToArrayBuffer: jest.fn(),
}));

const MockRequest = jest.mocked(request);
const OriginalResizeObserver = globalThis.ResizeObserver;

beforeAll(() => {
  globalThis.ResizeObserver = jest.fn().mockImplementation(() => ({
    observe: jest.fn(),
    unobserve: jest.fn(),
    disconnect: jest.fn(),
  }));
});

it('locates the source table even when the chunk includes a generated caption', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML =
    '<p data-docx-paragraph-host="true">建设方案</p>' +
    '<table><tr><td><p data-docx-paragraph-host="true">DeepSeek API</p></td>' +
    '<td><p data-docx-paragraph-host="true">200 万 Token</p></td></tr></table>';

  const match = locateDocxSource(
    viewer,
    '<table><caption>Table Location: 建设方案</caption>' +
      '<tr><td>DeepSeek API</td><td>200万 Token</td></tr></table>',
  );

  expect(match.cells.map((cell) => cell.textContent)).toEqual([
    'DeepSeek API',
    '200 万 Token',
  ]);
});

it('locates GFM pipe tables from parsed Markdown in DOCX preview', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML =
    '<table><tbody>' +
    '<tr><td>项目</td><td>说明</td></tr>' +
    '<tr><td>DeepSeek API</td><td>200 万 Token</td></tr>' +
    '</tbody></table>';

  const match = locateDocxSource(
    viewer,
    '**建设方案**\n\n| 项目 | 说明 |\n| --- | --- |\n| DeepSeek API | 200万 Token |',
  );

  expect(match.cells.map((cell) => cell.textContent)).toEqual([
    '项目',
    '说明',
    'DeepSeek API',
    '200 万 Token',
  ]);
});

it('bridges consecutive form-control rows with differing checkbox glyphs between matched anchors', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML =
    '<table><tbody>' +
    '<tr><td>源IP地址:</td><td>172.80.21.126</td><td>目的IP地址:</td><td>any</td></tr>' +
    '<tr><td>服务/端口:</td><td>32000-32010</td><td>协议:</td><td>TCP □UDP</td></tr>' +
    '<tr><td>动作:</td><td colspan="3">阻断 允许</td></tr>' +
    '<tr><td>变更详情:</td><td colspan="3">开放端口 32000 到 32010</td></tr>' +
    '</tbody></table>';

  const match = locateDocxSource(
    viewer,
    '<table>' +
      '<tr><td>源IP地址:</td><td>172.80.21.126</td><td>目的IP地址:</td><td>any</td></tr>' +
      '<tr><td>服务/端口:</td><td>32000-32010</td><td>协议:</td><td>RTCP □UDP</td></tr>' +
      '<tr><td>动作:</td><td>£阻断 R允许</td></tr>' +
      '<tr><td>变更详情:</td><td>开放端口 32000 到 32010</td></tr>' +
      '</table>',
  );

  expect(match.cells.map((cell) => cell.textContent)).toEqual([
    '源IP地址:',
    '172.80.21.126',
    '目的IP地址:',
    'any',
    '服务/端口:',
    '32000-32010',
    '协议:',
    'TCP □UDP',
    '动作:',
    '阻断 允许',
    '变更详情:',
    '开放端口 32000 到 32010',
  ]);
});

afterAll(() => {
  globalThis.ResizeObserver = OriginalResizeObserver;
});

describe('DocPreviewer', () => {
  beforeEach(() => {
    mockEditorImportDocxFile = mockImportDocxFile;
    mockImportDocxFile.mockClear();
    mockImportDocxFile.mockImplementation(async () => {
      // Mimic @extend-ai/react-docx returning a new callback after import.
      mockEditorImportDocxFile = jest.fn().mockResolvedValue(undefined);
    });
    MockRequest.mockResolvedValue({
      data: new Blob([new Uint8Array([0x50, 0x4b, 0x03, 0x04])], {
        type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      }),
    } as never);
  });

  it('loads the document once even when importDocxFile identity changes', async () => {
    const { rerender } = render(
      <DocPreviewer url="http://example.com/document.docx" />,
    );

    await waitFor(() => {
      expect(mockImportDocxFile).toHaveBeenCalledTimes(1);
    });

    rerender(<DocPreviewer url="http://example.com/document.docx" />);

    await waitFor(() => {
      expect(screen.getByTestId('docx-viewer')).toBeInTheDocument();
    });
    expect(mockImportDocxFile).toHaveBeenCalledTimes(1);
  });

  it('disables internal DOCX page virtualization to avoid update loops', async () => {
    render(<DocPreviewer url="http://example.com/document.docx" />);

    await waitFor(() => {
      expect(screen.getByTestId('docx-viewer')).toBeInTheDocument();
    });

    expect(screen.getByTestId('docx-viewer')).toHaveAttribute(
      'data-page-virtualization',
      JSON.stringify({ enabled: false }),
    );
  });

  it('scrolls the Word preview to the selected chunk without reloading the file', async () => {
    const originalBounds = Range.prototype.getBoundingClientRect;
    Range.prototype.getBoundingClientRect = jest.fn().mockReturnValue({
      top: 600,
      width: 120,
      height: 24,
    });
    try {
      const url = 'http://example.com/document.docx';
      const { rerender } = render(<DocPreviewer url={url} />);
      const viewer = await screen.findByTestId('docx-viewer');
      const viewport = viewer.closest('.overflow-auto');
      expect(viewport?.scrollTop).toBe(0);

      rerender(<DocPreviewer url={url} selectedText="Token 服务建设与预算" />);
      await waitFor(() => expect(viewport?.scrollTop).toBe(600));
      expect(mockImportDocxFile).toHaveBeenCalledTimes(1);
    } finally {
      Range.prototype.getBoundingClientRect = originalBounds;
    }
  });
});

it('matches the selected rows across Word pages, including empty cells, without adjacent rows', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML = ['标题', '申请日期', '备注', '签字', '其他']
    .map(
      (text, i) =>
        '<table><tr data-docx-table-index="1" data-docx-row-index="' +
        i +
        '"><td>' +
        text +
        '：</td><td></td></tr></table>',
    )
    .join('');
  const selected = locateDocxSource(
    viewer,
    '<table><tr><td>申请日期:</td><td></td></tr><tr><td>备注:</td><td></td></tr><tr><td>签字:</td><td></td></tr></table>',
  );
  expect(selected.cells.map((cell) => cell.textContent)).toEqual([
    '申请日期：',
    '',
    '备注：',
    '',
    '签字：',
    '',
  ]);
});

it('matches all unique Word passages when a generated heading interrupts the text', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML =
    '<p data-docx-paragraph-host="true">甲方要求</p><p data-docx-paragraph-host="true">其他条件</p><p data-docx-paragraph-host="true">乙方承诺</p>';
  expect(
    locateDocxSource(viewer, '## 自动标题\n甲方要求\n乙方承诺').ranges.map(
      (range) => range.toString(),
    ),
  ).toEqual(['甲方要求', '乙方承诺']);
});

it('keeps a Word form row with different checkbox glyphs between matching fields', () => {
  const viewer = document.createElement('div');
  viewer.innerHTML =
    '<table><tr><td>服务</td><td>SSH</td></tr><tr><td>动作</td><td>☐阻断 ☑允许</td></tr><tr><td>原因</td><td>测试</td></tr></table>';
  const selected = locateDocxSource(
    viewer,
    viewer.innerHTML.replace('☐阻断 ☑允许', '£阻断 R允许'),
  );
  expect(selected.cells).toHaveLength(6);
});
