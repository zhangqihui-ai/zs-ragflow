import Editor, {
  loader,
  type BeforeMount,
  type OnChange,
  type OnMount,
} from '@monaco-editor/react';
import { AlertCircle } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useIsDarkTheme } from '@/components/theme-provider';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import type { Field } from './field-type';
import {
  formatFieldsAsJsonSchema,
  validateAndParseJsonSchema,
} from './schema-codec';
import './workspace.css';

loader.config({ paths: { vs: '/vs' } });

const SchemaLightTheme = 'extraction-schema-light';
const SchemaDarkTheme = 'extraction-schema-dark';
const MarkerOwner = 'extraction-schema-validation';

const SchemaEditorOptions = {
  minimap: { enabled: false },
  fontSize: 13.5,
  lineHeight: 22,
  fontFamily: "'SF Mono', 'JetBrains Mono', Menlo, Monaco, Consolas, monospace",
  lineNumbers: 'on' as const,
  lineNumbersMinChars: 3,
  lineDecorationsWidth: 12,
  glyphMargin: false,
  folding: true,
  wordWrap: 'on' as const,
  scrollBeyondLastLine: false,
  automaticLayout: true,
  tabSize: 2,
  insertSpaces: true,
  formatOnPaste: true,
  renderLineHighlight: 'gutter' as const,
  overviewRulerLanes: 0,
  hideCursorInOverviewRuler: true,
  smoothScrolling: true,
  padding: { top: 14, bottom: 14 },
  scrollbar: {
    verticalScrollbarSize: 8,
    horizontalScrollbarSize: 8,
    useShadows: false,
  },
};

type MonacoApi = Parameters<BeforeMount>[0];
type MonacoEditorInstance = Parameters<OnMount>[0];

function defineSchemaThemes(monaco: MonacoApi) {
  monaco.editor.defineTheme(SchemaLightTheme, {
    base: 'vs',
    inherit: true,
    rules: [],
    colors: {
      'editor.background': '#ffffff',
      'editorGutter.background': '#ffffff',
      'editorLineNumber.foreground': '#9ca3af',
      'editorLineNumber.activeForeground': '#4b5563',
      'editor.lineHighlightBackground': '#00000006',
      'scrollbarSlider.background': '#0000001a',
      'scrollbarSlider.hoverBackground': '#00000030',
      'scrollbarSlider.activeBackground': '#00000045',
    },
  });

  monaco.editor.defineTheme(SchemaDarkTheme, {
    base: 'vs-dark',
    inherit: true,
    rules: [],
    colors: {
      'editor.background': '#202020',
      'editorGutter.background': '#202020',
      'editorLineNumber.foreground': '#757575',
      'editorLineNumber.activeForeground': '#d4d4d4',
      'editor.lineHighlightBackground': '#ffffff08',
      'scrollbarSlider.background': '#ffffff1f',
      'scrollbarSlider.hoverBackground': '#ffffff36',
      'scrollbarSlider.activeBackground': '#ffffff4d',
    },
  });
}

export interface JsonSchemaDialogProps {
  open: boolean;
  fields: Field[];
  rootDescription?: string;
  onOpenChange: (open: boolean) => void;
  onApply: (fields: Field[], rootDescription?: string) => void;
}

export function JsonSchemaDialog({
  open,
  fields,
  rootDescription,
  onOpenChange,
  onApply,
}: JsonSchemaDialogProps) {
  const isDarkTheme = useIsDarkTheme();
  const [text, setText] = useState('');
  const editorRef = useRef<MonacoEditorInstance | null>(null);
  const monacoRef = useRef<MonacoApi | null>(null);
  const wasOpenRef = useRef(false);

  useEffect(() => {
    if (open && !wasOpenRef.current) {
      setText(formatFieldsAsJsonSchema(fields, rootDescription));
    }
    wasOpenRef.current = open;
  }, [open, fields, rootDescription]);

  const validation = useMemo(() => validateAndParseJsonSchema(text), [text]);
  const editorTheme = isDarkTheme ? SchemaDarkTheme : SchemaLightTheme;
  const editorThemeRef = useRef(editorTheme);
  editorThemeRef.current = editorTheme;

  const syncMarkers = useCallback(() => {
    const editor = editorRef.current;
    const monaco = monacoRef.current;
    if (!editor || !monaco) return;
    const model = editor.getModel();
    if (!model) return;
    if (validation.valid) {
      monaco.editor.setModelMarkers(model, MarkerOwner, []);
      return;
    }
    const { line, column, endLine, endColumn, message } = validation.error;
    monaco.editor.setModelMarkers(model, MarkerOwner, [
      {
        severity: monaco.MarkerSeverity.Error,
        startLineNumber: line,
        startColumn: column,
        endLineNumber: endLine,
        endColumn: endColumn,
        message,
      },
    ]);
  }, [validation]);

  const syncMarkersRef = useRef(syncMarkers);
  syncMarkersRef.current = syncMarkers;

  useEffect(() => {
    syncMarkers();
  }, [syncMarkers]);

  useEffect(() => {
    if (!monacoRef.current) return;
    monacoRef.current.editor.setTheme(editorTheme);
  }, [editorTheme]);

  useEffect(() => {
    if (!open) {
      editorRef.current = null;
      monacoRef.current = null;
    }
  }, [open]);

  const handleBeforeMount: BeforeMount = useCallback((monaco) => {
    defineSchemaThemes(monaco);
  }, []);

  const handleMount: OnMount = useCallback((editor, monaco) => {
    editorRef.current = editor;
    monacoRef.current = monaco;
    defineSchemaThemes(monaco);
    monaco.editor.setTheme(editorThemeRef.current);
    syncMarkersRef.current();
  }, []);

  const handleChange: OnChange = useCallback((nextValue) => {
    setText(nextValue ?? '');
  }, []);

  const handleCancel = useCallback(() => {
    onOpenChange(false);
  }, [onOpenChange]);

  const handleApply = useCallback(() => {
    if (!validation.valid) return;
    onApply(validation.fields, validation.description);
    onOpenChange(false);
  }, [validation, onApply, onOpenChange]);

  const handleRevealError = useCallback(() => {
    if (validation.valid) return;
    const editor = editorRef.current;
    if (!editor) return;
    const position = {
      lineNumber: validation.error.line,
      column: validation.error.column,
    };
    editor.revealPositionInCenter(position);
    editor.setPosition(position);
    editor.focus();
  }, [validation]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="ex-schema-dialog">
        <div className="ex-schema-header">
          <DialogTitle className="ex-schema-title">
            批量编辑完整 JSON Schema
          </DialogTitle>
          <span
            role="status"
            className={
              validation.valid
                ? 'ex-schema-badge ex-schema-badge-valid'
                : 'ex-schema-badge ex-schema-badge-invalid'
            }
          >
            {validation.valid ? '格式有效' : '格式无效'}
          </span>
        </div>
        <DialogDescription className="sr-only">
          编辑完整的 JSON Schema 字段定义，支持行号、语法高亮与实时格式校验。
        </DialogDescription>
        <div
          data-input-surface=""
          aria-invalid={!validation.valid}
          className={
            validation.valid
              ? 'ex-schema-editor'
              : 'ex-schema-editor ex-schema-editor-invalid'
          }
        >
          {open && (
            <Editor
              height="100%"
              language="json"
              theme={editorTheme}
              value={text}
              beforeMount={handleBeforeMount}
              onMount={handleMount}
              onChange={handleChange}
              options={SchemaEditorOptions}
              loading={<div className="ex-schema-loading">正在加载编辑器…</div>}
            />
          )}
        </div>
        {!validation.valid && (
          <div role="alert" className="ex-schema-error">
            <AlertCircle size={14} className="ex-schema-error-icon" />
            <span className="ex-schema-error-text">
              第 {validation.error.line} 行，第 {validation.error.column} 列：
              {validation.error.message}
            </span>
            <button
              type="button"
              className="ex-schema-error-locate"
              onClick={handleRevealError}
            >
              定位错误
            </button>
          </div>
        )}
        <div className="ex-schema-footer">
          <Button
            type="button"
            variant="outline"
            className="ex-schema-btn ex-schema-btn-cancel"
            onClick={handleCancel}
          >
            取消
          </Button>
          <Button
            type="button"
            disabled={!validation.valid}
            className="ex-schema-btn ex-schema-btn-apply"
            onClick={handleApply}
          >
            应用修改
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
