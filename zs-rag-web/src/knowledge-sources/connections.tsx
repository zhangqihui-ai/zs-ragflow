import { engines } from "./database-model";
import { DatabaseEditor } from "./database-editor";
import { DatabaseCard } from "./database-detail";
import { SourceEditor } from "./source-editor";
import { ExternalCard } from "./source-card";
import { useState, type MouseEvent } from "react";
import { Plus } from "lucide-react";
import { AddedSourceCard } from "@/pages/user-setting/data-source/component/added-source-card";
import { useAddDataSource } from "@/pages/user-setting/data-source/hooks";
import { useDataSourceInfo } from "@/pages/user-setting/data-source/constant";
import AddDataSourceModal from "@/pages/user-setting/data-source/add-datasource-modal";
import { Dialog } from "./dialogs";

export const Databases = ["mysql", "postgresql", "bigquery"];
export const CustomSources: Record<string, Omit<SourceTemplate, "id">> = {
  minio: {
    name: "MinIO",
    description: "连接自建 MinIO 对象存储服务",
    icon: <img className="ks-minio-logo" src="/minio-logo.svg" alt="" />,
  },
};
const External = [
  { title: "Wiki / 知识库文档", keys: ["feishu_wiki", "confluence"] },
  { title: "网盘 / 对象存储 / 文件协议", keys: ["s3", "minio"] },
  { title: "代码库 / 研发管理", keys: ["github", "gitlab"] },
  { title: "即时通讯 / 邮箱", keys: ["outlook", "imap"] },
  { title: "CRM / 客服 / 网页与接口", keys: ["rest_api"] },
];

export function isExternalSource(source: string) {
  return External.some((category) => category.keys.includes(source));
}

export function AddConnection({ database }: { database: boolean }) {
  const [visible, setVisible] = useState(false);
  const [source, setSource] = useState("");
  function finish() {
    setSource("");
  }
  const { dataSourceInfo } = useDataSourceInfo();
  const {
    addSource,
    addingModalVisible,
    addLoading,
    showAddingModal,
    hideAddingModal,
    handleAddOk,
  } = useAddDataSource({});
  const title = database ? "添加数据库" : "添加外部文档源";
  function show() {
    setVisible(true);
  }
  function close() {
    setVisible(false);
  }
  function choose(e: MouseEvent<HTMLButtonElement>) {
    const id = e.currentTarget.value;
    close();
    if (!database || engines.includes(id)) {
      setSource(id);
      return;
    }
    showAddingModal({ id, ...(CustomSources[id] ?? dataSourceInfo[id]) });
  }
  const categories = database ? [{ title: "数据库类型", keys: Databases }] : External;
  const resolveInfo = (id: string) => CustomSources[id] ?? dataSourceInfo[id];
  return (
    <>
      <button className="ks-primary" onClick={show}>
        <Plus size={16} />
        {title}
      </button>
      {visible && (
        <Dialog title={title} close={close}>
          {categories.map((category) => (
            <section key={category.title} className="ks-providers">
              <p>{category.title}</p>
              {category.keys.map((id) => {
                const info = resolveInfo(id);
                return (
                  <button type="button" key={id} value={id} onClick={choose}>
                    {info.icon}
                    {id === "minio" ? <span className="sr-only">{info.name}</span> : info.name}
                  </button>
                );
              })}
            </section>
          ))}
        </Dialog>
      )}
      {source &&
        (engines.includes(source) ? (
          <DatabaseEditor source={source} close={finish} />
        ) : (
          <SourceEditor source={source} title={resolveInfo(source).name} close={finish} />
        ))}
      {addingModalVisible && addSource && (
        <AddDataSourceModal
          visible
          sourceData={addSource}
          loading={addLoading}
          hideModal={hideAddingModal}
          onOk={handleAddOk}
        />
      )}
    </>
  );
}

export function Connections({ groups }: { groups: ConnectorGroup[] }) {
  const databases = groups.filter((group) => engines.includes(group.id));
  const otherGroups = groups.filter((group) => !engines.includes(group.id));
  return (
    <div className="ks-connections">
      {!!databases.length && (
        <section className="ks-provider" aria-label="数据库连接">
          {databases.flatMap((group) =>
            group.list.map((entry) => (
              <DatabaseCard key={entry.id} entry={entry} engine={group.name} icon={group.icon} />
            )),
          )}
        </section>
      )}
      {groups.length ? (
        otherGroups.map((group) =>
          isExternalSource(group.id) ? (
            <section key={group.id} className="ks-provider" aria-label={group.name}>
              {group.id !== "minio" && (
                <h3>
                  {group.icon}
                  {group.name}
                  <small>{group.list.length}</small>
                </h3>
              )}
              {group.list.map((entry) => (
                <ExternalCard key={entry.id} title={group.name} entry={entry} />
              ))}
            </section>
          ) : (
            <AddedSourceCard key={group.id} {...group} />
          ),
        )
      ) : (
        <p className="ks-empty">暂无已配置的连接</p>
      )}
    </div>
  );
}
