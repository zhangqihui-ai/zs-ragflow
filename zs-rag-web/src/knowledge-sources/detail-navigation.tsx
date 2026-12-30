import { ArrowLeft } from "lucide-react";
import { Link } from "react-router";

type DetailNavigationProps = {
  to: string;
  label: string;
  name: string;
  badge: string;
};

export function DetailNavigation({ to, label, name, badge }: DetailNavigationProps) {
  return (
    <div className="ks-detail-navigation" role="navigation" aria-label={label + "导航"}>
      <Link to={to} aria-label={"返回" + label + "列表"}>
        <ArrowLeft size={15} aria-hidden="true" />
        {label}
      </Link>
      <h2 className="truncate" title={name}>
        {name}
      </h2>
      <span className="truncate" title={badge}>
        {badge}
      </span>
    </div>
  );
}
