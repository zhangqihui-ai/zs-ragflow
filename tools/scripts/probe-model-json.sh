#!/usr/bin/env bash
set -eu

usage() {
    cat <<'EOF'
用法：bash probe-model-json.sh <Base URL> <模型 ID>
示例：bash probe-model-json.sh 'https://gateway.example/v1' 'model-id'

使用 OpenAI 兼容的 Chat Completions 接口。Base URL 可带完整的 /chat/completions 路径。
需要 curl。有 jq 时会自动校验，否则显示原始响应供人工判断。
可通过 API_KEY 传入密钥，或按提示输入，无鉴权时直接回车。
EOF
}

if [[ ${1:-} == -h || ${1:-} == --help ]]; then
    usage
    exit 0
fi
if [[ $# -ne 2 || -z $2 || $2 =~ [[:cntrl:]] || ! $1 =~ ^https?://[^/]+ ]]; then
    usage >&2
    exit 2
fi

if ! command -v curl >/dev/null; then
    printf '缺少依赖 curl\n' >&2
    exit 2
fi
has_jq=false
if command -v jq >/dev/null; then
    has_jq=true
fi

endpoint=${1%/}
if [[ $endpoint != */chat/completions ]]; then
    endpoint+=/chat/completions
fi
# Model IDs may contain quotes or backslashes. Control characters were rejected above.
model_json=${2//\\/\\\\}
model_json=${model_json//\"/\\\"}
api_key=${API_KEY:-}
unset API_KEY
if [[ -z $api_key && -t 0 ]]; then
    read -r -s -p 'API Key（无鉴权直接回车）: ' api_key || exit 2
    printf '\n' >&2
fi

probe() {
    local label=$1 format=$2 validation=$3
    local payload response http_status body finish_reason content
    local -a curl_args=(--silent --show-error --connect-timeout 10 --max-time 120
        --header 'Content-Type: application/json' --data-binary @-
        --write-out $'\n%{http_code}')

    printf '\n=== %s ===\n' "$label"
    if [[ -n $api_key ]]; then
        curl_args+=(--header "Authorization: Bearer $api_key")
    fi
    printf -v payload '{"model":"%s","stream":false,"response_format":%s,"messages":[{"role":"user","content":"请在一个 JSON 对象中给出一条简短的测试结果。"}]}' \
        "$model_json" "$format"
    if ! response=$(curl "${curl_args[@]}" "$endpoint" <<< "$payload"); then
        printf '结果：请求失败，请检查连接或超时。\n'
        return 1
    fi

    http_status=${response##*$'\n'}
    body=${response%$'\n'*}
    printf 'HTTP %s\n' "$http_status"
    if [[ $has_jq == false ]]; then
        printf '原始响应\n%s\n' "$body"
        [[ $http_status == 2?? ]]
        return
    fi
    if ! jq -e 'type == "object"' >/dev/null 2>&1 <<< "$body"; then
        printf '结果：接口外层回包不是 JSON 对象。\n'
        return 1
    fi
    if [[ $http_status != 2?? ]] || jq -e '.error != null' >/dev/null <<< "$body"; then
        jq -c '.error // .message // .detail // "接口返回错误"' <<< "$body"
        return 1
    fi

    finish_reason=$(jq -r '.choices[0].finish_reason // "未返回"' <<< "$body")
    printf 'finish_reason: %s\n' "$finish_reason"
    jq -c '.choices[0].message | {content, refusal}' <<< "$body"
    if [[ $finish_reason != stop && $finish_reason != 未返回 ]] ||
        jq -e '.choices[0].message.refusal | strings | length > 0' >/dev/null <<< "$body"; then
        printf '结果：生成未正常结束或模型拒答，本次无法确认格式支持。\n'
        return 1
    fi
    content=$(jq -r '.choices[0].message.content | strings' <<< "$body")
    if ! jq -en --arg content "$content" "(\$content | fromjson) | $validation" >/dev/null 2>&1; then
        printf '结果：content 未通过格式校验。\n'
        return 1
    fi
    printf '结果：回包通过格式校验。\n'
}

schema_format='{
    "type": "json_schema",
    "json_schema": {
        "name": "schema_probe",
        "strict": true,
        "schema": {
            "type": "object",
            "properties": {
                "probe": {"type": "string", "enum": ["schema_ok_7f3"]},
                "count": {"type": "integer"}
            },
            "required": ["probe", "count"],
            "additionalProperties": false
        }
    }
}'
schema_check='type == "object" and keys == ["count", "probe"] and
    .probe == "schema_ok_7f3" and (.count | type == "number" and floor == .)'

schema_ok=false
json_ok=false
if probe '严格 JSON Schema' "$schema_format" "$schema_check"; then
    schema_ok=true
fi
if probe 'JSON 模式' '{"type":"json_object"}' 'type == "object"'; then
    json_ok=true
fi

if [[ $has_jq == false ]]; then
    printf '\n人工检查 choices[0].message.content，外层 HTTP 回包是 JSON 不代表模型输出合格。\n'
    printf '严格 Schema：content 解码后应该只有两个字段，probe 为 "schema_ok_7f3"，count 为整数。\n'
    printf 'JSON 模式：content 解码后应是合法 JSON 对象。\n'
    printf '收到拒答或 finish_reason=length 等中断状态时，本次无法确认模式支持。\n'
    [[ $schema_ok == true || $json_ok == true ]]
elif [[ $schema_ok == true ]]; then
    printf '\n结论：严格 Schema 回包符合测试约束。\n'
elif [[ $json_ok == true ]]; then
    printf '\n结论：JSON 模式返回了合法对象。要确认网关执行了模式约束，可核对实际转发的 response_format。\n'
else
    printf '\n结论：本次未确认任何模式可用，请查看上面的 HTTP 状态和结束原因。\n'
    exit 1
fi
