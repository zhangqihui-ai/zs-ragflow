import { Form } from '@/components/ui/form';
import { TooltipProvider } from '@/components/ui/tooltip';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useForm } from 'react-hook-form';
import { AgenticTemplateFormField } from './agentic-template-form-field';

const DefaultTemplate = 'default template';
const FieldName = 'prompt_config.agentic_rag.content';
const Config = {
  defaults: { content: DefaultTemplate },
  override: null,
  available_tools: [
    {
      name: 'grep_chunks',
      description: 'Find exact matches.\n\nTool parameters',
    },
    { name: 'search_bm25_chunks', description: 'Rank keyword matches.' },
  ],
};

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, options?: { defaultValue?: string }) =>
      options?.defaultValue ?? key,
  }),
}));

function Harness({
  defaultValues,
  tools = Config.available_tools,
}: {
  defaultValues: Record<string, unknown>;
  tools?: Array<{
    name: string;
    description: string;
    compiled_artifact?: boolean;
  }>;
}) {
  const form = useForm({ defaultValues, mode: 'onChange' });

  return (
    <TooltipProvider>
      <Form {...form}>
        <AgenticTemplateFormField
          name={FieldName}
          config={Config}
          tools={tools}
        />
      </Form>
    </TooltipProvider>
  );
}

describe('AgenticTemplateFormField', () => {
  it('shows the tool catalog beneath the template without parameter details', () => {
    render(<Harness defaultValues={{ prompt_config: {} }} />);
    const heading = screen.getByRole('heading', {
      name: 'chat.agenticAvailableTools',
    });
    expect(
      screen.getByRole('textbox').compareDocumentPosition(heading) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    for (const { name } of Config.available_tools)
      expect(screen.getByText(name)).toBeInTheDocument();
    expect(screen.getByText('Find exact matches.')).toBeInTheDocument();
    expect(screen.queryByText('Tool parameters')).not.toBeInTheDocument();
    expect(screen.getByText('web_search')).toBeInTheDocument();
  });

  it('highlights compiled tools and drops them when the selected corpus changes', () => {
    const defaultValues = { prompt_config: {} };
    const { rerender } = render(
      <Harness
        defaultValues={defaultValues}
        tools={[
          ...Config.available_tools,
          {
            name: 'graph_explore',
            description: 'Explore the compiled knowledge graph.',
            compiled_artifact: true,
          },
        ]}
      />,
    );

    expect(screen.getByText('graph_explore')).toHaveClass('font-semibold');
    expect(screen.getByText('grep_chunks')).not.toHaveClass('font-semibold');

    rerender(<Harness defaultValues={defaultValues} />);

    expect(screen.queryByText('graph_explore')).not.toBeInTheDocument();
    expect(screen.getByText('grep_chunks')).toBeInTheDocument();
  });
  it('fills the shipped template only when the field has no value', async () => {
    render(<Harness defaultValues={{ prompt_config: {} }} />);

    await waitFor(() =>
      expect(screen.getByRole('textbox')).toHaveValue(DefaultTemplate),
    );
  });

  it('keeps an explicitly blank value instead of autofilling it', () => {
    render(
      <Harness
        defaultValues={{
          prompt_config: { agentic_rag: { content: '' } },
        }}
      />,
    );

    expect(screen.getByRole('textbox')).toHaveValue('');
  });

  it('resets custom content to the shipped template', () => {
    render(
      <Harness
        defaultValues={{
          prompt_config: { agentic_rag: { content: 'custom template' } },
        }}
      />,
    );

    fireEvent.click(
      screen.getByRole('button', { name: 'chat.resetToDefault' }),
    );

    expect(screen.getByRole('textbox')).toHaveValue(DefaultTemplate);
  });

  it('keeps the field empty after the autofilled template is cleared', async () => {
    render(<Harness defaultValues={{ prompt_config: {} }} />);
    const textarea = screen.getByRole('textbox');

    await waitFor(() => expect(textarea).toHaveValue(DefaultTemplate));
    fireEvent.change(textarea, { target: { value: '' } });

    await waitFor(() => expect(textarea).toHaveValue(''));
  });
});
