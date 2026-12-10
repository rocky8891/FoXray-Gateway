import { XrayPage } from "./views";
import type { State } from "./api";
import type { Act } from "./nodes";
import "./proxy_page.css";
export function ProxyPage({state,act}:{state:State;act:Act}) {
 return <XrayPage state={state} act={act} variant="network" />;
}
