import { validFields, type Field } from './field-type';

export type SourceSpan = {
  line: number;
  column: number;
  endLine: number;
  endColumn: number;
};

export type SchemaValidationError = {
  line: number;
  column: number;
  endLine: number;
  endColumn: number;
  message: string;
};

export type SchemaValidationResult =
  | {
      valid: true;
      fields: Field[];
      description?: string;
    }
  | {
      valid: false;
      error: SchemaValidationError;
    };

type JsonObjectProperty = {
  key: string;
  keySpan: SourceSpan;
  value: JsonNode;
};

type JsonNode =
  | { kind: 'object'; properties: JsonObjectProperty[]; span: SourceSpan }
  | { kind: 'array'; items: JsonNode[]; span: SourceSpan }
  | { kind: 'string'; value: string; span: SourceSpan }
  | { kind: 'number'; value: number; span: SourceSpan }
  | { kind: 'boolean'; value: boolean; span: SourceSpan }
  | { kind: 'null'; value: null; span: SourceSpan };

class JsonSyntaxError extends Error {
  span: SourceSpan;

  constructor(message: string, span: SourceSpan) {
    super(message);
    this.span = span;
  }
}

type ItemType = Exclude<Field['type'], 'array'>;
type PrimitiveType = Exclude<ItemType, 'object'>;

const MaxFieldCount = 100;

const SupportedTopLevelTypes = new Set([
  'string',
  'number',
  'integer',
  'boolean',
  'date',
  'object',
  'array',
]);

const SupportedPrimitiveTypes = new Set([
  'string',
  'number',
  'integer',
  'boolean',
  'date',
]);

const SupportedArrayItemTypes = new Set([
  'string',
  'number',
  'integer',
  'boolean',
  'date',
  'object',
]);

type Cursor = {
  index: number;
  line: number;
  column: number;
};

function parseJsonWithLocations(input: string): JsonNode {
  const len = input.length;
  const cursor: Cursor = { index: 0, line: 1, column: 1 };

  const pointSpan = (pos: Cursor = cursor): SourceSpan => ({
    line: pos.line,
    column: pos.column,
    endLine: pos.line,
    endColumn: pos.column + 1,
  });

  const makeSpan = (start: Cursor, end: Cursor): SourceSpan => ({
    line: start.line,
    column: start.column,
    endLine: end.line,
    endColumn: Math.max(
      end.column,
      start.line === end.line ? start.column + 1 : 1,
    ),
  });

  const snapshot = (): Cursor => ({ ...cursor });

  const peek = () => (cursor.index < len ? input[cursor.index] : '');

  const advance = (): string => {
    const ch = input[cursor.index++];
    if (ch === '\r') {
      if (input[cursor.index] === '\n') {
        cursor.index++;
      }
      cursor.line++;
      cursor.column = 1;
      return '\n';
    }
    if (ch === '\n') {
      cursor.line++;
      cursor.column = 1;
      return '\n';
    }
    cursor.column++;
    return ch;
  };

  const skipWhitespace = () => {
    while (cursor.index < len) {
      const ch = input[cursor.index];
      if (ch === ' ' || ch === '\t' || ch === '\n' || ch === '\r') {
        advance();
      } else {
        break;
      }
    }
  };

  const parseString = (): { value: string; span: SourceSpan } => {
    const start = snapshot();
    advance();
    let result = '';
    while (cursor.index < len) {
      const ch = peek();
      if (ch === '"') {
        advance();
        return { value: result, span: makeSpan(start, snapshot()) };
      }
      if (ch === '\n' || ch === '\r') {
        throw new JsonSyntaxError('字符串未正确闭合', pointSpan());
      }
      if (ch.charCodeAt(0) < 0x20) {
        throw new JsonSyntaxError('字符串中包含未转义的控制字符', pointSpan());
      }
      if (ch === '\\') {
        const escStart = snapshot();
        advance();
        if (cursor.index >= len) {
          throw new JsonSyntaxError(
            '字符串转义序列不完整',
            pointSpan(escStart),
          );
        }
        const esc = advance();
        switch (esc) {
          case '"':
            result += '"';
            break;
          case '\\':
            result += '\\';
            break;
          case '/':
            result += '/';
            break;
          case 'b':
            result += '\b';
            break;
          case 'f':
            result += '\f';
            break;
          case 'n':
            result += '\n';
            break;
          case 'r':
            result += '\r';
            break;
          case 't':
            result += '\t';
            break;
          case 'u': {
            let hex = '';
            for (let i = 0; i < 4; i++) {
              const h = peek();
              if (!/[0-9a-fA-F]/.test(h)) {
                throw new JsonSyntaxError(
                  '无效的 Unicode 转义序列',
                  makeSpan(escStart, snapshot()),
                );
              }
              hex += advance();
            }
            result += String.fromCharCode(parseInt(hex, 16));
            break;
          }
          default:
            throw new JsonSyntaxError(
              `无效的转义字符 "\\${esc}"`,
              makeSpan(escStart, snapshot()),
            );
        }
      } else {
        result += advance();
      }
    }
    throw new JsonSyntaxError(
      '字符串未正确闭合，缺少结束引号 "',
      pointSpan(start),
    );
  };

  const parseNumber = (): JsonNode => {
    const start = snapshot();
    const startIndex = cursor.index;
    if (peek() === '-') {
      advance();
    }
    if (peek() === '0') {
      advance();
      if (/[0-9]/.test(peek())) {
        throw new JsonSyntaxError('数字不能包含前导零', pointSpan());
      }
    } else if (/[1-9]/.test(peek())) {
      while (/[0-9]/.test(peek())) {
        advance();
      }
    } else {
      throw new JsonSyntaxError('无效的数字格式', pointSpan());
    }
    if (peek() === '.') {
      advance();
      if (!/[0-9]/.test(peek())) {
        throw new JsonSyntaxError('小数点后缺少数字', pointSpan());
      }
      while (/[0-9]/.test(peek())) {
        advance();
      }
    }
    if (peek() === 'e' || peek() === 'E') {
      advance();
      if (peek() === '+' || peek() === '-') {
        advance();
      }
      if (!/[0-9]/.test(peek())) {
        throw new JsonSyntaxError('指数部分缺少数字', pointSpan());
      }
      while (/[0-9]/.test(peek())) {
        advance();
      }
    }
    const raw = input.slice(startIndex, cursor.index);
    const value = Number(raw);
    if (!Number.isFinite(value)) {
      throw new JsonSyntaxError(
        '数字超出有效范围',
        makeSpan(start, snapshot()),
      );
    }
    return { kind: 'number', value, span: makeSpan(start, snapshot()) };
  };

  const parseLiteral = (
    expected: 'true' | 'false' | 'null',
    nodeKind: 'boolean' | 'null',
    nodeValue: boolean | null,
  ): JsonNode => {
    const start = snapshot();
    for (let i = 0; i < expected.length; i++) {
      if (peek() !== expected[i]) {
        throw new JsonSyntaxError(
          `意外的符号 "${peek() || 'EOF'}"，期望 "${expected}"`,
          pointSpan(),
        );
      }
      advance();
    }
    if (nodeKind === 'boolean') {
      return {
        kind: 'boolean',
        value: nodeValue as boolean,
        span: makeSpan(start, snapshot()),
      };
    }
    return { kind: 'null', value: null, span: makeSpan(start, snapshot()) };
  };

  function parseValue(): JsonNode {
    skipWhitespace();
    const ch = peek();
    if (!ch) {
      throw new JsonSyntaxError('JSON 内容意外结束', pointSpan());
    }
    if (ch === '{') return parseObject();
    if (ch === '[') return parseArray();
    if (ch === '"') {
      const str = parseString();
      return { kind: 'string', value: str.value, span: str.span };
    }
    if (ch === '-' || (ch >= '0' && ch <= '9')) return parseNumber();
    if (ch === 't') return parseLiteral('true', 'boolean', true);
    if (ch === 'f') return parseLiteral('false', 'boolean', false);
    if (ch === 'n') return parseLiteral('null', 'null', null);
    throw new JsonSyntaxError(`意外的字符 "${ch}"`, pointSpan());
  }

  function parseObject(): JsonNode {
    const start = snapshot();
    advance();
    skipWhitespace();
    const properties: JsonObjectProperty[] = [];
    const seenKeys = new Set<string>();
    if (peek() === '}') {
      advance();
      return { kind: 'object', properties, span: makeSpan(start, snapshot()) };
    }
    while (true) {
      skipWhitespace();
      if (peek() !== '"') {
        const ch = peek();
        throw new JsonSyntaxError(
          ch
            ? `期望双引号包裹的属性名，实际遇到 "${ch}"`
            : '对象未闭合，缺少 "}"',
          pointSpan(),
        );
      }
      const keyToken = parseString();
      if (seenKeys.has(keyToken.value)) {
        throw new JsonSyntaxError(
          `对象中存在重复的属性名 "${keyToken.value}"`,
          keyToken.span,
        );
      }
      seenKeys.add(keyToken.value);
      skipWhitespace();
      if (peek() !== ':') {
        throw new JsonSyntaxError(
          `属性 "${keyToken.value}" 后缺少冒号 ":"`,
          pointSpan(),
        );
      }
      advance();
      skipWhitespace();
      const value = parseValue();
      properties.push({
        key: keyToken.value,
        keySpan: keyToken.span,
        value,
      });
      skipWhitespace();
      const next = peek();
      if (next === ',') {
        const commaPos = snapshot();
        advance();
        skipWhitespace();
        if (peek() === '}') {
          throw new JsonSyntaxError(
            '对象末尾不允许存在多余逗号 ","',
            pointSpan(commaPos),
          );
        }
        continue;
      }
      if (next === '}') {
        advance();
        return {
          kind: 'object',
          properties,
          span: makeSpan(start, snapshot()),
        };
      }
      throw new JsonSyntaxError(
        next
          ? `期望逗号 "," 或 "}"，实际遇到 "${next}"`
          : '对象未闭合，缺少 "}"',
        pointSpan(),
      );
    }
  }

  function parseArray(): JsonNode {
    const start = snapshot();
    advance();
    skipWhitespace();
    const items: JsonNode[] = [];
    if (peek() === ']') {
      advance();
      return { kind: 'array', items, span: makeSpan(start, snapshot()) };
    }
    while (true) {
      skipWhitespace();
      items.push(parseValue());
      skipWhitespace();
      const next = peek();
      if (next === ',') {
        const commaPos = snapshot();
        advance();
        skipWhitespace();
        if (peek() === ']') {
          throw new JsonSyntaxError(
            '数组末尾不允许存在多余逗号 ","',
            pointSpan(commaPos),
          );
        }
        continue;
      }
      if (next === ']') {
        advance();
        return { kind: 'array', items, span: makeSpan(start, snapshot()) };
      }
      throw new JsonSyntaxError(
        next
          ? `期望逗号 "," 或 "]"，实际遇到 "${next}"`
          : '数组未闭合，缺少 "]"',
        pointSpan(),
      );
    }
  }

  skipWhitespace();
  if (cursor.index >= len) {
    throw new JsonSyntaxError('JSON Schema 内容不能为空', pointSpan());
  }
  const root = parseValue();
  skipWhitespace();
  if (cursor.index < len) {
    throw new JsonSyntaxError(`JSON 结尾存在多余内容 "${peek()}"`, pointSpan());
  }
  return root;
}

function getProp(
  node: Extract<JsonNode, { kind: 'object' }>,
  key: string,
): JsonObjectProperty | undefined {
  return node.properties.find((prop) => prop.key === key);
}

function parseRequiredSet(
  parentObj: Extract<JsonNode, { kind: 'object' }>,
  propertyNames: Set<string>,
): Set<string> | SchemaValidationError {
  const requiredProp = getProp(parentObj, 'required');
  if (!requiredProp) {
    return new Set<string>();
  }
  if (requiredProp.value.kind !== 'array') {
    return {
      ...requiredProp.value.span,
      message: 'required 必须是字符串数组',
    };
  }
  const required = new Set<string>();
  for (const item of requiredProp.value.items) {
    if (item.kind !== 'string') {
      return {
        ...item.span,
        message: 'required 数组中的每一项必须是字段名字符串',
      };
    }
    const name = item.value;
    if (!name.trim() || name.trim() !== name) {
      return {
        ...item.span,
        message: 'required 中的字段名不能为空且不能包含首尾空格',
      };
    }
    if (required.has(name)) {
      return {
        ...item.span,
        message: `required 中存在重复字段 "${name}"`,
      };
    }
    if (!propertyNames.has(name)) {
      return {
        ...item.span,
        message: `required 引用了未在 properties 中定义的字段 "${name}"`,
      };
    }
    required.add(name);
  }
  return required;
}

function isValidationError(value: unknown): value is SchemaValidationError {
  return (
    typeof value === 'object' &&
    value !== null &&
    'line' in value &&
    'column' in value &&
    'message' in value
  );
}

function resolveScalarType(
  rawType: string,
  format: string | undefined,
): PrimitiveType {
  if (
    rawType === 'date' ||
    (rawType === 'string' && (format === 'date' || format === 'date-time'))
  ) {
    return 'date';
  }
  return rawType as PrimitiveType;
}

function parseObjectProperties(
  parentObj: Extract<JsonNode, { kind: 'object' }>,
  nested: boolean,
  contextLabel: string,
): Field[] | SchemaValidationError {
  const propsProp = getProp(parentObj, 'properties');
  if (!propsProp) {
    return {
      ...parentObj.span,
      message: `${contextLabel}缺少 properties 对象定义`,
    };
  }
  if (propsProp.value.kind !== 'object') {
    return {
      ...propsProp.value.span,
      message: `${contextLabel}的 properties 必须是 JSON 对象`,
    };
  }
  const propEntries = propsProp.value.properties;
  if (propEntries.length === 0) {
    return {
      ...propsProp.value.span,
      message: `${contextLabel}的 properties 不能为空，请至少定义一个字段`,
    };
  }
  if (propEntries.length > MaxFieldCount) {
    return {
      ...propsProp.value.span,
      message: `${contextLabel}的字段数量不能超过 ${MaxFieldCount} 个`,
    };
  }

  const propertyNames = new Set<string>();
  for (const entry of propEntries) {
    if (!entry.key.trim() || entry.key.trim() !== entry.key) {
      return {
        ...entry.keySpan,
        message: '字段名称不能为空且不能包含首尾空格',
      };
    }
    propertyNames.add(entry.key);
  }

  const requiredSet = parseRequiredSet(parentObj, propertyNames);
  if (isValidationError(requiredSet)) {
    return requiredSet;
  }

  const fields: Field[] = [];

  for (const entry of propEntries) {
    const fieldName = entry.key;
    if (entry.value.kind !== 'object') {
      return {
        ...entry.value.span,
        message: `字段 "${fieldName}" 的 Schema 定义必须是对象`,
      };
    }
    const fieldObj = entry.value;

    const descProp = getProp(fieldObj, 'description');
    let description: string | undefined;
    if (descProp) {
      if (descProp.value.kind !== 'string') {
        return {
          ...descProp.value.span,
          message: `字段 "${fieldName}" 的 description 必须是字符串`,
        };
      }
      if (descProp.value.value) {
        description = descProp.value.value;
      }
    }

    const formatProp = getProp(fieldObj, 'format');
    let format: string | undefined;
    if (formatProp) {
      if (formatProp.value.kind !== 'string') {
        return {
          ...formatProp.value.span,
          message: `字段 "${fieldName}" 的 format 必须是字符串`,
        };
      }
      format = formatProp.value.value;
    }

    const typeProp = getProp(fieldObj, 'type');
    if (!typeProp) {
      return {
        ...fieldObj.span,
        message: `字段 "${fieldName}" 缺少 type 属性`,
      };
    }
    if (typeProp.value.kind !== 'string') {
      return {
        ...typeProp.value.span,
        message: `字段 "${fieldName}" 的 type 必须是字符串`,
      };
    }

    const rawType = typeProp.value.value;
    if (nested && (rawType === 'object' || rawType === 'array')) {
      return {
        ...typeProp.value.span,
        message: `子字段 "${fieldName}" 暂不支持嵌套 ${rawType} 类型`,
      };
    }
    const allowed = nested ? SupportedPrimitiveTypes : SupportedTopLevelTypes;
    if (!allowed.has(rawType)) {
      return {
        ...typeProp.value.span,
        message: nested
          ? `子字段 "${fieldName}" 的 type "${rawType}" 无效，支持 string、number、integer、boolean、date`
          : `字段 "${fieldName}" 的 type "${rawType}" 无效，支持 string、number、integer、boolean、date、object、array`,
      };
    }

    const mappedType: Field['type'] =
      rawType === 'object' || rawType === 'array'
        ? rawType
        : resolveScalarType(rawType, format);

    const field: Field = {
      name: fieldName,
      type: mappedType,
    };
    if (description !== undefined) {
      field.description = description;
    }
    if (requiredSet.has(fieldName)) {
      field.required = true;
    }

    if (mappedType === 'object') {
      const children = parseObjectProperties(
        fieldObj,
        true,
        `对象字段 "${fieldName}"`,
      );
      if (isValidationError(children)) {
        return children;
      }
      field.children = children;
    } else if (mappedType === 'array') {
      const itemsProp = getProp(fieldObj, 'items');
      if (!itemsProp) {
        return {
          ...fieldObj.span,
          message: `数组字段 "${fieldName}" 缺少 items 定义`,
        };
      }
      if (itemsProp.value.kind !== 'object') {
        return {
          ...itemsProp.value.span,
          message: `数组字段 "${fieldName}" 的 items 必须是对象`,
        };
      }
      const itemsObj = itemsProp.value;
      const itemsTypeProp = getProp(itemsObj, 'type');
      if (!itemsTypeProp) {
        return {
          ...itemsObj.span,
          message: `数组字段 "${fieldName}" 的 items 缺少 type 定义`,
        };
      }
      if (itemsTypeProp.value.kind !== 'string') {
        return {
          ...itemsTypeProp.value.span,
          message: `数组字段 "${fieldName}" 的 items.type 必须是字符串`,
        };
      }
      const rawItemType = itemsTypeProp.value.value;
      if (!SupportedArrayItemTypes.has(rawItemType)) {
        return {
          ...itemsTypeProp.value.span,
          message: `数组字段 "${fieldName}" 的 items.type "${rawItemType}" 无效，支持 string、number、integer、boolean、date、object`,
        };
      }
      const itemFormatProp = getProp(itemsObj, 'format');
      let itemFormat: string | undefined;
      if (itemFormatProp) {
        if (itemFormatProp.value.kind !== 'string') {
          return {
            ...itemFormatProp.value.span,
            message: `数组字段 "${fieldName}" 的 items.format 必须是字符串`,
          };
        }
        itemFormat = itemFormatProp.value.value;
      }

      if (rawItemType === 'object') {
        field.item_type = 'object';
        const children = parseObjectProperties(
          itemsObj,
          true,
          `数组字段 "${fieldName}" 的 items`,
        );
        if (isValidationError(children)) {
          return children;
        }
        field.children = children;
      } else {
        field.item_type = resolveScalarType(rawItemType, itemFormat);
      }
    }

    fields.push(field);
  }

  return fields;
}

export function validateAndParseJsonSchema(
  text: string,
): SchemaValidationResult {
  let root: JsonNode;
  try {
    root = parseJsonWithLocations(text);
    JSON.parse(text);
  } catch (err) {
    if (err instanceof JsonSyntaxError) {
      return {
        valid: false,
        error: {
          ...err.span,
          message: err.message,
        },
      };
    }
    return {
      valid: false,
      error: {
        line: 1,
        column: 1,
        endLine: 1,
        endColumn: 2,
        message: err instanceof Error ? err.message : 'JSON 语法无效',
      },
    };
  }

  if (root.kind !== 'object') {
    return {
      valid: false,
      error: {
        ...root.span,
        message: 'JSON Schema 根节点必须是 JSON 对象（{ ... }）',
      },
    };
  }

  const rootDescProp = getProp(root, 'description');
  let rootDescription: string | undefined;
  if (rootDescProp) {
    if (rootDescProp.value.kind !== 'string') {
      return {
        valid: false,
        error: {
          ...rootDescProp.value.span,
          message: '根节点的 description 必须是字符串',
        },
      };
    }
    if (rootDescProp.value.value) {
      rootDescription = rootDescProp.value.value;
    }
  }

  const rootTypeProp = getProp(root, 'type');
  if (!rootTypeProp) {
    return {
      valid: false,
      error: {
        ...root.span,
        message: '根节点缺少 "type": "object"',
      },
    };
  }
  if (
    rootTypeProp.value.kind !== 'string' ||
    rootTypeProp.value.value !== 'object'
  ) {
    return {
      valid: false,
      error: {
        ...rootTypeProp.value.span,
        message: '根节点的 type 必须为 "object"',
      },
    };
  }

  const parsedFields = parseObjectProperties(root, false, '根节点');
  if (isValidationError(parsedFields)) {
    return { valid: false, error: parsedFields };
  }

  if (!validFields(parsedFields)) {
    return {
      valid: false,
      error: {
        ...root.span,
        message: '字段定义不符合抽取规则，请检查字段名称、类型及子字段',
      },
    };
  }

  return {
    valid: true,
    fields: parsedFields,
    description: rootDescription,
  };
}

function buildPropertiesSchema(rows: Field[]): {
  properties: Record<string, Record<string, unknown>>;
  required: string[];
} {
  const properties: Record<string, Record<string, unknown>> = {};
  const required: string[] = [];

  for (const field of rows) {
    const name = field.name.trim();
    if (!name) continue;

    const schema: Record<string, unknown> = {};
    if (field.description) {
      schema.description = field.description;
    }

    if (field.type === 'date') {
      schema.type = 'string';
      schema.format = 'date';
    } else if (field.type === 'object') {
      const child = buildPropertiesSchema(field.children ?? []);
      schema.type = 'object';
      schema.properties = child.properties;
      if (child.required.length > 0) {
        schema.required = child.required;
      }
    } else if (field.type === 'array') {
      const itemType: ItemType = field.item_type ?? 'object';
      let items: Record<string, unknown>;
      if (itemType === 'object') {
        const child = buildPropertiesSchema(field.children ?? []);
        items = {
          type: 'object',
          properties: child.properties,
        };
        if (child.required.length > 0) {
          items.required = child.required;
        }
      } else if (itemType === 'date') {
        items = { type: 'string', format: 'date' };
      } else {
        items = { type: itemType };
      }
      schema.type = 'array';
      schema.items = items;
    } else {
      schema.type = field.type;
    }

    properties[name] = schema;
    if (field.required) {
      required.push(name);
    }
  }

  return { properties, required };
}

export function fieldsToJsonSchema(
  fields: Field[],
  rootDescription?: string,
): Record<string, unknown> {
  const { properties, required } = buildPropertiesSchema(fields);
  const schema: Record<string, unknown> = {};
  if (rootDescription) {
    schema.description = rootDescription;
  }
  schema.type = 'object';
  schema.properties = properties;
  if (required.length > 0) {
    schema.required = required;
  }
  return schema;
}

export function formatFieldsAsJsonSchema(
  fields: Field[],
  rootDescription?: string,
): string {
  return JSON.stringify(fieldsToJsonSchema(fields, rootDescription), null, 2);
}
