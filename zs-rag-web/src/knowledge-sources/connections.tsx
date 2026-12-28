import { useState, type MouseEvent } from "react";
import { Plus } from "lucide-react";
import { AddedSourceCard } from "@/pages/user-setting/data-source/component/added-source-card";
import { useAddDataSource } from "@/pages/user-setting/data-source/hooks";
import { useDataSourceInfo } from "@/pages/user-setting/data-source/constant";
import AddDataSourceModal from "@/pages/user-setting/data-source/add-datasource-modal";
import { Dialog } from "./dialogs";

export const Databases = ["mysql", "postgresql", "bigquery"];
const External = [
  { title: "Wiki / 知识库文档", keys: ["feishu_wiki", "confluence"] },
  { title: "网盘 / 对象存储 / 文件协议", keys: ["s3"] },
  { title: "代码库 / 研发管理", keys: ["github", "gitlab"] },
  { title: "即时通讯 / 邮箱", keys: ["outlook", "imap"] },
  { title: "CRM / 客服 / 网页与接口", keys: ["rest_api"] },
];

export function AddConnection({ database }: { database: boolean }) {
  const [visible, setVisible] = useState(false);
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
    showAddingModal({ id, ...dataSourceInfo[id] });
  }
  const categories = database ? [{ title: "数据库类型", keys: Databases }] : External;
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
              {category.keys.map((id) => (
                <button type="button" key={id} value={id} onClick={choose}>
                  {dataSourceInfo[id].icon}
                  {dataSourceInfo[id].name}
                </button>
              ))}
            </section>
          ))}
        </Dialog>
      )}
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
  return (
    <div className="ks-connections">
      {groups.length ? (
        groups.map((group) => <AddedSourceCard key={group.id} {...group} />)
      ) : (
        <p className="ks-empty">暂无已配置的连接</p>
      )}
    </div>
  );
}
