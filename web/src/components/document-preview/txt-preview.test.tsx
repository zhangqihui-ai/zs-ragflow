import { decodeBlobText } from '@/utils/file-util';
import request from '@/utils/request';
import { render, waitFor } from '@testing-library/react';
import { TxtPreviewer } from './txt-preview';

jest.mock('@/utils/request', () => ({
  __esModule: true,
  default: jest.fn(),
}));
jest.mock('@/utils/file-util', () => ({ decodeBlobText: jest.fn() }));
jest.mock('@/components/ui/message', () => ({
  __esModule: true,
  default: { error: jest.fn() },
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

it('scrolls the loaded preview to the cited passage and keeps the full source', async () => {
  const passage = '每日每时。\r\n　　变化无端。';
  const source = '前一段。\r\n' + passage + '\r\n后一段。';
  jest.mocked(request).mockResolvedValue({ data: new Blob() } as never);
  jest.mocked(decodeBlobText).mockResolvedValue(source);
  const bounds = jest
    .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
    .mockImplementation(function (this: HTMLElement) {
      return { top: this.tagName === 'MARK' ? 900 : 100 } as DOMRect;
    });
  const height = jest
    .spyOn(Element.prototype, 'clientHeight', 'get')
    .mockReturnValue(400);

  try {
    const { container, rerender } = render(
      <TxtPreviewer url="/source" selectedText="每日每时。变化无端。" />,
    );
    await waitFor(() => {
      expect(container.querySelector('mark')?.textContent).toBe(passage);
    });
    expect(container.querySelector('mark')?.className).toContain(
      'var(--dashboard-blue)',
    );
    expect(container.querySelector('pre')?.textContent).toBe(source);
    expect(container.firstElementChild?.scrollTop).toBe(700);

    rerender(<TxtPreviewer url="/source" selectedText="后一段。" />);
    expect(container.querySelector('mark')?.textContent).toBe('后一段。');
    expect(request).toHaveBeenCalledTimes(1);
  } finally {
    height.mockRestore();
    bounds.mockRestore();
  }
});
