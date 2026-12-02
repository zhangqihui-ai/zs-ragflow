import { AgentCategory } from '@/constants/agent';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AgentDropdown } from './agent-dropdown';

const mockCopyPipeline = jest.fn();

jest.mock('@/hooks/use-agent-request', () => ({
  useCopyPipeline: () => ({ copyPipeline: mockCopyPipeline, copying: false }),
  useDeleteAgent: () => ({ deleteAgent: jest.fn() }),
}));
jest.mock('@/hooks/use-user-setting-request', () => ({
  useFetchUserInfo: () => ({ data: { id: 'owner' } }),
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock('./agent-tag-editor', () => ({ AgentTagEditor: () => null }));

function openMenu(canvasCategory: string, ownerId: string) {
  const onCardClick = jest.fn();
  const agent = {
    id: 'pipeline',
    title: 'Pipeline',
    canvas_category: canvasCategory,
    user_id: ownerId,
    canvas_type: null,
    create_date: '',
    create_time: 0,
    description: null,
    dsl: {
      components: {},
      history: [],
      globals: {},
      variables: {},
      retrieval: [],
    },
    nickname: 'Owner',
    operator_permission: 0,
    permission: 'me',
    update_date: '',
    update_time: 0,
  };
  render(
    <div onClick={onCardClick}>
      <AgentDropdown
        agent={agent}
        showAgentRenameModal={jest.fn()}
        showPrivilegeModal={jest.fn()}
      >
        <button type="button">More</button>
      </AgentDropdown>
    </div>,
  );
  fireEvent.keyDown(screen.getByRole('button', { name: 'More' }), {
    key: 'ArrowDown',
  });
  return onCardClick;
}

beforeEach(() => {
  mockCopyPipeline.mockReset();
});

it('saves a copy with the confirmed name without opening the card', async () => {
  mockCopyPipeline.mockImplementationOnce((_params, options) => {
    options.onSuccess(true);
  });
  const onCardClick = openMenu(AgentCategory.DataflowCanvas, 'owner');
  for (const name of ['common.rename', 'flow.editTags', 'common.delete']) {
    expect(screen.getByRole('menuitem', { name })).toBeInTheDocument();
  }
  fireEvent.click(screen.getByRole('menuitem', { name: 'common.copy' }));
  expect(screen.getByRole('dialog', { name: 'common.rename' })).toBeVisible();
  const nameInput = screen.getByTestId('rename-name-input');
  expect(nameInput).toHaveValue('Pipeline - 副本');
  expect(mockCopyPipeline).not.toHaveBeenCalled();
  fireEvent.change(nameInput, { target: { value: '自定义副本' } });
  fireEvent.click(screen.getByRole('button', { name: 'common.save' }));

  await waitFor(() => {
    expect(mockCopyPipeline).toHaveBeenCalledWith(
      { canvasId: 'pipeline', title: '自定义副本' },
      expect.any(Object),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
  });
  expect(onCardClick).not.toHaveBeenCalled();
});

it('closes the naming dialog without copying on cancel', () => {
  const onCardClick = openMenu(AgentCategory.DataflowCanvas, 'owner');
  fireEvent.click(screen.getByRole('menuitem', { name: 'common.copy' }));
  fireEvent.click(screen.getByRole('button', { name: 'Close' }));
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(mockCopyPipeline).not.toHaveBeenCalled();
  expect(onCardClick).not.toHaveBeenCalled();
});

it('keeps the entered name available after a rejected save', async () => {
  mockCopyPipeline.mockImplementationOnce((_params, options) => {
    options.onSuccess(false);
  });
  openMenu(AgentCategory.DataflowCanvas, 'owner');
  fireEvent.click(screen.getByRole('menuitem', { name: 'common.copy' }));
  const nameInput = screen.getByTestId('rename-name-input');
  fireEvent.change(nameInput, { target: { value: '已有名称' } });
  fireEvent.click(screen.getByRole('button', { name: 'common.save' }));
  await waitFor(() => expect(mockCopyPipeline).toHaveBeenCalledTimes(1));
  expect(nameInput).toBeVisible();
  expect(nameInput).toHaveValue('已有名称');
});

it.each([
  [AgentCategory.AgentCanvas, 'owner'],
  [AgentCategory.DataflowCanvas, 'another-user'],
])('hides Copy for a %s owned by %s', (category, ownerId) => {
  openMenu(category, ownerId);
  expect(screen.queryByRole('menuitem', { name: 'common.copy' })).toBeNull();
});
