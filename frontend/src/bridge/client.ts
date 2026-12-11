import type {TaskSummary} from '../task-monitor';
declare global {interface Window{go?:{desktop:{App:{Invoke:(method:string,params:string)=>Promise<{result?:unknown;error?:{code:string;message:string}}>}}}}}
const taskStartedListeners = new Set<(task: TaskSummary) => void>();
export function onTaskStarted(listener: (task: TaskSummary) => void) {
 taskStartedListeners.add(listener);
 return () => { taskStartedListeners.delete(listener); };
}
export async function invoke<T=any>(method:string,params:unknown={}):Promise<T>{
 const reply=window.go?await window.go.desktop.App.Invoke(method,JSON.stringify(params)):await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})}).then(r=>{if(!r.ok)throw Error('连接本地后端失败: '+r.status);return r.json()});
 if(reply.error)throw new Error(reply.error.message);
 if(['Run.Start','Run.Retry','Run.Resume'].includes(method)){for(const listener of taskStartedListeners)listener(reply.result as TaskSummary)}
 if(method==='Import.Start'){for(const listener of taskStartedListeners)listener(reply.result.task as TaskSummary)}
 return reply.result as T;
}
export function bytesToBase64(bytes:Uint8Array){let raw='';for(let i=0;i<bytes.length;i+=8192)raw+=String.fromCharCode(...bytes.subarray(i,i+8192));return btoa(raw)}
export async function saveExport(projectId:string,revision:number,format:string,filename:string,bytes:Uint8Array,progress:(s:string)=>void){
 const hash=[...new Uint8Array(await crypto.subtle.digest('SHA-256',bytes as Uint8Array<ArrayBuffer>))].map(v=>v.toString(16).padStart(2,'0')).join('');const start=await invoke('Export.Begin',{projectId,revision,format,filename,size:bytes.length,sha256:hash});try{for(let i=0,sequence=0;i<bytes.length;i+=start.chunkBytes,sequence++){progress(`传输 ${Math.min(i+start.chunkBytes,bytes.length)} / ${bytes.length} 字节`);await invoke('Export.Chunk',{exportId:start.exportId,sequence,data:bytesToBase64(bytes.subarray(i,i+start.chunkBytes))});}progress('正在安全保存');return await invoke('Export.Finish',{exportId:start.exportId});}catch(e){await invoke('Export.Cancel',{exportId:start.exportId}).catch(()=>{});throw e;}
}
