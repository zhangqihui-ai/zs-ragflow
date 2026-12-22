import { Check, Minus } from "lucide-react";
import { RoleLabels } from "./department-directory";

const roles = ["owner", "admin", "normal", "viewer"];
const capabilities = [
  ["企业管理", "转让、归档企业或授予 Admin", "owner"],
  ["企业管理", "修改企业信息、管理普通成员和部门", "admin"],
  ["企业管理", "查看和导出审计日志", "admin"],
  ["企业配置", "管理模型和 MCP", "admin"],
  ["知识库", "创建知识库", "normal"],
  ["知识库", "上传、编辑文档和下载原件（需写入权限）", "normal"],
  ["知识库", "查看已授权的知识库", "viewer"],
  ["应用", "创建和编辑业务资源", "normal"],
  ["应用", "使用已授权的问答、搜索和智能体", "viewer"],
];

export function WorkspaceRolesPanel() {
  return (
    <section className="space-y-3 text-sm">
      <p className="text-text-secondary">
        所有角色均遵守知识库的个人、部门和企业可见范围。部门共享默认包含下级部门。只有平台管理员可调整存储配额。
      </p>
      <div className="team-table-scroll rounded-lg border border-border-default">
        <table className="w-full enterprise-roles text-center text-sm">
          <thead className="bg-bg-card text-text-secondary">
            <tr>
              <th className="p-3 text-left" scope="col">
                范围
              </th>
              <th className="p-3 text-left" scope="col">
                操作
              </th>
              {roles.map((role) => (
                <th key={role} scope="col" className="w-24 p-3">
                  <span
                    className="member-role rounded-md px-2 py-0.5 text-xs font-medium"
                    data-role={role}
                  >
                    {RoleLabels[role]}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {capabilities.map(([group, label, minimum], index) => (
              <tr key={label} className="border-t border-border-default">
                {capabilities[index - 1]?.[0] !== group && (
                  <td
                    className="p-3 text-left text-text-secondary"
                    rowSpan={capabilities.filter(([value]) => value === group).length}
                  >
                    {group}
                  </td>
                )}
                <th scope="row" className="p-3 text-left font-normal">
                  {label}
                </th>
                {roles.map((role, i) => (
                  <td key={role}>
                    {i <= roles.indexOf(minimum) ? (
                      <Check
                        className="mx-auto text-state-success"
                        size={16}
                        role="img"
                        aria-label="允许"
                      />
                    ) : (
                      <Minus
                        className="mx-auto text-text-secondary opacity-50"
                        size={14}
                        role="img"
                        aria-label="不允许"
                      />
                    )}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
