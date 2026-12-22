import { ModelTreeSelect } from '@/components/model-tree-select';
import { PipelineModelScope, pipelineDefault } from '../../pipeline-model';

const chatTypes = ['chat'];

type Props = {
  value?: string;
  disabled: boolean;
  onChange: (value?: string) => void;
};

export function ExtractionModelSelect({ value, disabled, onChange }: Props) {
  function select(ref: string) {
    onChange(ref === pipelineDefault ? undefined : ref);
  }

  return (
    <div className="ex-model-select">
      <PipelineModelScope>
        <ModelTreeSelect
          modelTypes={chatTypes}
          value={value || pipelineDefault}
          onChange={select}
          disabled={disabled}
          className="min-w-0 flex-1"
          testId="extraction-model"
        />
      </PipelineModelScope>
    </div>
  );
}
