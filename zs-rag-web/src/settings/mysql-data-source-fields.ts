import { renderMySQLTablePicker } from "./mysql-table-picker";

export const MySQLSyncMode = {
  TableXLSX: "table_xlsx",
  Row: "row",
} as const;

export const DefaultMySQLMaxRowsPerFile = 5000;

export const mysqlDataSourceExtraDefaults = {
  sync_mode: MySQLSyncMode.TableXLSX,
  max_rows_per_file: DefaultMySQLMaxRowsPerFile,
  tables: [] as string[],
};

type DataSourceFieldOption = {
  label: string;
  value: string;
};

type DataSourceField = {
  name: string;
  label: string;
  type: unknown;
  required?: boolean;
  placeholder?: string;
  options?: DataSourceFieldOption[];
  tooltip?: string;
  defaultValue?: unknown;
  validation?: { min?: number; message?: string };
  shouldRender?: (values: Record<string, unknown>) => boolean;
  render?: (fieldProps: Record<string, unknown>) => unknown;
};

type MySQLFormFieldTypes = {
  Select: unknown;
  Number: unknown;
  Tag: unknown;
};

function readSyncMode(values: Record<string, unknown>): string {
  const config = values?.config;
  if (config && typeof config === "object" && "sync_mode" in config) {
    const mode = (config as Record<string, unknown>).sync_mode;
    if (typeof mode === "string" && mode.trim()) {
      return mode.trim();
    }
  }
  return MySQLSyncMode.TableXLSX;
}

function isTableXLSXMode(values: Record<string, unknown>): boolean {
  return readSyncMode(values) !== MySQLSyncMode.Row;
}

function isRowMode(values: Record<string, unknown>): boolean {
  return readSyncMode(values) === MySQLSyncMode.Row;
}

export function enhanceMySQLDataSourceFields<T extends DataSourceField>(
  fields: T[],
  fieldTypes: MySQLFormFieldTypes,
): T[] {
  const modeFields: DataSourceField[] = [
    {
      label: "同步模式",
      name: "config.sync_mode",
      type: fieldTypes.Select,
      required: true,
      options: [
        { label: "按表生成 Excel（推荐）", value: MySQLSyncMode.TableXLSX },
        { label: "按行生成文档", value: MySQLSyncMode.Row },
      ],
      tooltip:
        "按表生成 Excel 会将每张表（或自定义 SQL 结果）导出为 .xlsx 表格文档，配合知识库的「表格」切片方式效果更好；按行生成文档会将每条记录导出为单独文档。",
    },
    {
      label: "单文件最大行数",
      name: "config.max_rows_per_file",
      type: fieldTypes.Number,
      required: false,
      placeholder: String(DefaultMySQLMaxRowsPerFile),
      shouldRender: isTableXLSXMode,
      validation: {
        min: 0,
        message: "单文件最大行数不能小于 0（填 0 表示不拆分）",
      },
      tooltip: "单张表超过该行数时自动拆分为多个 .xlsx 文件（默认 5000，填 0 表示不拆分）。",
    },
    {
      label: "选择数据表",
      name: "config.tables",
      type: fieldTypes.Tag,
      required: false,
      defaultValue: [],
      tooltip:
        "勾选需要同步的数据表；留空则默认同步数据库中的全部表。若下方填写了自定义 SQL，则以 SQL 查询结果为准。",
      render: renderMySQLTablePicker,
    },
  ];

  const mapped = fields.map((field) => {
    if (field.name === "config.file_extension" || field.name === "config.metadata_columns") {
      return { ...field, shouldRender: isRowMode };
    }
    return field;
  });

  const passwordIndex = mapped.findIndex((field) => field.name === "config.credentials.password");
  if (passwordIndex < 0) {
    return [...(modeFields as T[]), ...mapped];
  }
  return [
    ...mapped.slice(0, passwordIndex + 1),
    ...(modeFields as T[]),
    ...mapped.slice(passwordIndex + 1),
  ];
}
