import { allowLeave } from "./drafts";

const storage: Record<string,string> = {
  settings:"global-settings.tab",monitoring:"monitor.module.v322",network:"network.tab",wireguard:"wireguard.tab",
  warp:"warp.tab",xray:"xray.tab",proxy:"proxy.tab",logs:"logs.tab.v301",
};
type Route={page:string;tab?:string;group?:string;anchor?:string};
const valid=(v?:string|null)=>v && /^[a-z0-9_-]{1,40}$/.test(v)?v:undefined;
const current=():Route|undefined=>history.state?.foxrayRoute;
export function remember(page:string,tab?:string,group?:string,anchor?:string) {
  const old=current();
  const route:Route={page,tab:valid(tab),group:valid(group),anchor:valid(anchor)};
  const same=old?.page===page;
  if(same && old.tab===route.tab && old.group===route.group && old.anchor===route.anchor)return;
  const url=new URL(location.href);
  url.hash=[page,route.tab,route.group,route.anchor].filter(Boolean).join("/");
  const replace=!old || (same&&!old.tab&&!!route.tab&&!route.anchor);
  history[replace?"replaceState":"pushState"]({...history.state,foxrayRoute:route},"",url);
}
export function rememberTab(tab:string,group?:string){
  const page=document.querySelector<HTMLElement>("main")?.dataset.modulePage;
  if(page && !(current()?.anchor && current()?.page===page && current()?.tab===tab))remember(page,tab,group);
}
export const GLOBAL_SETTINGS_ANCHORS: Record<string, string> = {
  service: ".manager-service-panel",
  modules: ".module-settings",
  monitor: ".monitor-master-settings",
  display: ".page-width-settings",
  background: ".page-background-settings",
  clock: ".clock-settings",
  refresh: ".compact-settings-card",
  data: ".data-policy-card",
  account: ".account-login-card",
  ddns: ".management-ddns-settings",
  https: ".https-settings",
  backup: ".config-backup-settings",
};

export async function restoreRoute(event:PopStateEvent, active:string, go:(r:Route)=>void){
  const route:Route|undefined=event.state?.foxrayRoute;
  if(!route || !valid(route.page))return;
  const sameProxy=active==="proxy"&&route.page===active;
  const anchorOnly=active==="settings"&&route.page===active&&route.tab==="global"&&localStorage.getItem("foxray.global-settings.tab")==="global";
  if(!sameProxy&&!anchorOnly&&!(await allowLeave())){
    const tab=document.querySelector<HTMLElement>('.secondary-nav [aria-selected=true]')?.dataset.tab;
    remember(active,tab);
    return;
  }
  const key=storage[route.page];
  if(key&&valid(route.tab))localStorage.setItem("foxray."+key,route.tab!);
  if(valid(route.group))localStorage.setItem("foxray.monitor.settings.module",route.group!);
  if(sameProxy&&route.tab)window.dispatchEvent(new CustomEvent("foxray:proxy-tab",{detail:route.tab}));
  else if(!anchorOnly)go(route);
  requestAnimationFrame(()=>{
    const selector = route.anchor ? GLOBAL_SETTINGS_ANCHORS[route.anchor] : undefined;
    if(selector)document.querySelector(selector)?.scrollIntoView({block:"start"});
    else document.querySelector(".page-scroll")?.scrollTo({top:0});
  });
}
export function tabKeys(event:KeyboardEvent){
  if(!(event.target instanceof HTMLElement)||event.altKey||event.ctrlKey||event.metaKey)return;
  const bar=event.target.closest<HTMLElement>('[role="tablist"]');
  if(!bar||!["ArrowLeft","ArrowRight","Home","End"].includes(event.key))return;
  const tabs=[...bar.querySelectorAll<HTMLElement>('[role="tab"]:not(:disabled),.module-tab-dropdown button[aria-haspopup]')].filter(t=>t.getClientRects().length);
  const i=tabs.findIndex(t=>t.contains(event.target as Node));
  if(i<0)return;
  event.preventDefault();
  const next=tabs[event.key==="Home"?0:event.key==="End"?tabs.length-1:(i+(event.key==="ArrowRight"?1:-1)+tabs.length)%tabs.length];
  next.focus();
  if(next.getAttribute("role")==="tab")next.click();
}
