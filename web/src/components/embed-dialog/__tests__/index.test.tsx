import { SharedFrom } from '@/constants/chat';
import { TooltipProvider } from '@/components/ui/tooltip';
import {
  useChatMcpPublication,
  useFetchChat,
  usePatchChat,
} from '@/hooks/use-chat-request';
import chatService from '@/services/next-chat-service';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

jest.mock('@/routes', () => ({
  Routes: {
    ChatWidget: '/chat/widget',
    AgentShare: '/agent/share',
    ChatShare: '/chat/share',
  },
}));

jest.mock('@/components/theme-provider', () => ({
  useIsDarkTheme: () => false,
}));

jest.mock('@/hooks/use-user-setting-request', () => ({
  useFetchUserInfo: () => ({ data: { id: 'owner' } }),
  useFetchSystemTokenList: () => ({
    data: [
      { token: 'other-token-9876', user_id: 'other', create_time: 1 },
      { token: 'own-private-token-1234', user_id: 'owner', create_time: 2 },
      {
        token: 'chat-scoped-token-5678',
        user_id: 'owner',
        dialog_id: 'chat-id',
        create_time: 3,
      },
    ],
  }),
  useCreateSystemToken: () => ({ createToken: jest.fn() }),
}));

jest.mock('@/services/next-chat-service', () => ({
  __esModule: true,
  default: { listOpenAIChatModels: jest.fn() },
}));

jest.mock('@/hooks/use-chat-request', () => ({
  useChatMcpPublication: jest.fn(),
  useFetchChat: jest.fn(),
  usePatchChat: jest.fn(),
}));

it('publishes and revokes the current assistant from the MCP tab', async () => {
  const update = jest.fn();
  const state = {
    published: false,
    isPending: false,
    isError: false,
    refetch: jest.fn(),
    isSaving: false,
    saveFailed: false,
    update,
  };
  jest.mocked(useChatMcpPublication).mockReturnValue(state);
  const dialog = (
    <TooltipProvider>
      <EmbedDialog
        visible
        hideModal={jest.fn()}
        token="current-chat"
        from={SharedFrom.Chat}
        beta="share-key"
        isAgent={false}
      />
    </TooltipProvider>
  );
  const { rerender } = render(dialog);
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'mcp.publishTab' }), {
    button: 0,
    ctrlKey: false,
  });
  expect(useChatMcpPublication).toHaveBeenCalledWith('current-chat');
  fireEvent.click(screen.getByRole('button', { name: 'mcp.publishChat' }));
  expect(update).toHaveBeenCalledWith(true);

  jest
    .mocked(useChatMcpPublication)
    .mockReturnValue({ ...state, published: true });
  rerender(
    <TooltipProvider>
      <EmbedDialog
        visible
        hideModal={jest.fn()}
        token="current-chat"
        from={SharedFrom.Chat}
        beta="share-key"
        isAgent={false}
      />
    </TooltipProvider>,
  );
  expect(
    screen.getByText(
      new URL('/api/v1/mcp/chat/current-chat', location.origin).href,
    ),
  ).toBeVisible();
  expect(screen.getByText(/Bearer <RAGFLOW_API_KEY>/)).toBeVisible();
  expect(screen.getByText('API Key ••••1234')).toBeVisible();
  expect(screen.queryByText(/own-private-token/)).toBeNull();
  const copyKey = screen.getByRole('button', { name: 'chat.apiKey' });
  expect(copyKey).toHaveAttribute('type', 'button');
  const originalCommand = Object.getOwnPropertyDescriptor(
    document,
    'execCommand',
  );
  let copiedText: string | undefined;
  const copy = jest.fn(() => {
    copiedText = document.getSelection()?.toString();
    return true;
  });
  Object.defineProperty(document, 'execCommand', {
    configurable: true,
    value: copy,
  });
  try {
    fireEvent.click(copyKey);
    expect(copy).toHaveBeenCalledWith('copy');
    expect(copiedText).toBe('own-private-token-1234');
  } finally {
    if (originalCommand)
      Object.defineProperty(document, 'execCommand', originalCommand);
    else Reflect.deleteProperty(document, 'execCommand');
  }
  fireEvent.click(
    screen.getByRole('button', { name: 'mcp.revokePublication' }),
  );
  fireEvent.click(
    await screen.findByTestId('confirm-delete-dialog-confirm-btn'),
  );
  expect(update).toHaveBeenCalledWith(false);
});

jest.mock('react-syntax-highlighter', () => ({
  Prism: ({ children }: { children?: React.ReactNode }) => (
    <pre>{children}</pre>
  ),
}));
jest.mock('react-syntax-highlighter/dist/esm/styles/prism', () => ({
  oneDark: {},
  oneLight: {},
}));

import EmbedDialog from '..';

const renderAgentEmbedDialog = (props: Record<string, unknown> = {}) =>
  render(
    <TooltipProvider>
      <EmbedDialog
        visible
        hideModal={jest.fn()}
        token="agent-token"
        from={SharedFrom.Agent}
        beta="beta-token"
        isAgent
        {...props}
      />
    </TooltipProvider>,
  );

beforeAll(() => {
  global.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  Element.prototype.scrollIntoView = () => {};
});

describe('EmbedDialog widget settings persistence', () => {
  it('saves the full dialog state including the Embed Setup fields', async () => {
    const onSaveWidgetSettings = jest.fn().mockResolvedValue(undefined);
    renderAgentEmbedDialog({ onSaveWidgetSettings });

    fireEvent.click(screen.getByRole('radio', { name: 'chat.dark' }));
    fireEvent.click(
      screen.getByRole('button', { name: 'flow.save widget settings' }),
    );

    await waitFor(() => expect(onSaveWidgetSettings).toHaveBeenCalledTimes(1));
    expect(onSaveWidgetSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        theme: 'dark',
        embedType: 'fullscreen',
        visibleAvatar: false,
        published: false,
        locale: '',
        userId: '',
        widgetTitle: '',
        widgetAccentColor: '#2563eb',
      }),
    );
  });

  it('restores the saved theme when reopened', () => {
    renderAgentEmbedDialog({ initialWidgetSettings: { theme: 'dark' } });

    expect(screen.getByRole('radio', { name: 'chat.dark' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'chat.light' })).not.toBeChecked();
    expect(
      screen.queryByRole('tab', { name: 'chat.openAIEmbedType' }),
    ).toBeNull();
  });

  it('uses the selected user key to look up the current chat API model', async () => {
    const patchChat = jest.fn().mockResolvedValue(0);
    jest.mocked(useFetchChat).mockReturnValue({
      data: {
        id: 'chat-id',
        prompt_config: {},
      } as import('@/interfaces/database/chat').IDialog,
      loading: false,
      refetch: jest.fn(),
    });
    jest.mocked(usePatchChat).mockReturnValue({
      data: undefined,
      patchChat,
      loading: false,
    });
    jest.mocked(chatService.listOpenAIChatModels).mockResolvedValue({
      status: 200,
      data: { object: 'list', data: [{ chat_id: 'chat-id', id: '三国助手' }] },
    } as import('axios').AxiosResponse);
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TooltipProvider>
          <EmbedDialog
            visible
            hideModal={jest.fn()}
            token="chat-id"
            from={SharedFrom.Chat}
            beta="share-key"
            isAgent={false}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );
    expect(
      screen.getByRole('radio', { name: 'chat.fullscreenChat' }),
    ).toBeChecked();
    expect(
      screen.getByRole('radio', { name: 'chat.floatingWidget' }),
    ).toBeVisible();
    const apiTab = screen.getByRole('tab', { name: 'chat.openAIEmbedType' });
    fireEvent.mouseDown(apiTab, { button: 0, ctrlKey: false });
    expect(await screen.findByText('三国助手')).toBeVisible();
    expect(apiTab).toHaveAttribute('aria-selected', 'true');
    expect(
      screen.getByRole('tab', { name: 'Widget Customization' }),
    ).toBeVisible();
    expect(
      screen.queryByRole('radio', { name: 'chat.fullscreenChat' }),
    ).toBeNull();
    expect(screen.queryByText(/own-private-token/)).toBeNull();
    expect(screen.queryByText(/9876/)).toBeNull();
    expect(screen.queryByText('search.embedCode')).toBeNull();
    expect(chatService.listOpenAIChatModels).toHaveBeenCalledWith(
      expect.objectContaining({
        headers: { Authorization: 'Bearer own-private-token-1234' },
      }),
      true,
    );
    const appendix = screen.getByRole('switch', {
      name: 'chat.openAIReferenceAppendix',
    });
    expect(appendix).toBeChecked();
    fireEvent.click(appendix);
    expect(patchChat).toHaveBeenCalledWith({
      chatId: 'chat-id',
      params: { prompt_config: { openai_reference_appendix: false } },
    });
    const reasoning = screen.getByRole('switch', {
      name: 'chat.openAIReturnReasoning',
    });
    expect(reasoning).toBeChecked();
    fireEvent.click(reasoning);
    expect(patchChat).toHaveBeenCalledWith({
      chatId: 'chat-id',
      params: { prompt_config: { openai_return_reasoning: false } },
    });

    const keyCopyButton = screen.getByRole('button', { name: 'chat.apiKey' });
    const form = keyCopyButton.closest('form')!;
    const onSubmit = jest.fn((event: Event) => event.preventDefault());
    form.addEventListener('submit', onSubmit);
    const clipboardCommand = jest.fn(() => true);
    const originalCommand = Object.getOwnPropertyDescriptor(
      document,
      'execCommand',
    );
    Object.defineProperty(document, 'execCommand', {
      configurable: true,
      value: clipboardCommand,
    });
    try {
      fireEvent.click(keyCopyButton);
      expect(clipboardCommand).toHaveBeenCalledWith('copy');
      expect(onSubmit).not.toHaveBeenCalled();
      expect(apiTab).toHaveAttribute('aria-selected', 'true');
      for (const name of [
        'Base URL',
        'chat.openAIChatModel',
        'chat.openAIRequestExample',
      ]) {
        expect(screen.getByRole('button', { name })).toHaveAttribute(
          'type',
          'button',
        );
      }
    } finally {
      form.removeEventListener('submit', onSubmit);
      if (originalCommand) {
        Object.defineProperty(document, 'execCommand', originalCommand);
      } else {
        Reflect.deleteProperty(document, 'execCommand');
      }
    }
  });
});
