import { CopyButton } from "./resource_controls";
import { PageHeader } from "./ui";
import type { ReactNode } from "react";

export function LogDetailHeading({ title, copyText, icon, description, actions }: {
  title: string; copyText?: string; icon?: ReactNode; description?: ReactNode; actions?: ReactNode;
}) {
  return <div className="log-detail-heading"><PageHeader title={title} icon={icon} description={description}
    actions={copyText === undefined && !actions ? undefined : <>{actions}{copyText !== undefined && <CopyButton text={copyText}/>}</>} /></div>;
}
