// Statistics shared by the offline page and its Node tests.
function quantile(values, p) {
  const sorted = [...values].sort((a,b)=>a-b);
  const x=(sorted.length-1)*p, i=Math.floor(x);
  return sorted[i]+(sorted[Math.ceil(x)]-sorted[i])*(x-i);
}
function rate(r) {
  return (r.ClientHits+r.WorkerHits)/((r.automatic?.Programs??8)+6-r.Passes);
}
function paired(before,after) {
  const deltas=after.map((r,i)=>100*(rate(r)-rate(before[i])));
  const wins=deltas.filter(x=>x>0).length, losses=deltas.filter(x=>x<0).length;
  const n=wins+losses;
  let part=2**-n, tail=part;
  for(let i=1;i<=Math.min(wins,losses);i++){
    part*=(n-i+1)/i;
    tail+=part;
  }
  return {deltas,wins,losses,ties:deltas.length-n,p:n?Math.min(1,2*tail):null};
}
function summary(rows) {
  const total=k=>rows.reduce((a,r)=>a+r[k],0);
  const client=total('ClientHits'), worker=total('WorkerHits');
  const local=total('LocalCompiles'), remote=total('RemoteCompiles');
  const eligible=client+worker+remote+local;
  return {client,worker,local,remote,eligible,total,
    hit:(client+worker)/eligible,contacts:rows.filter(r=>r.Workers>0).length,
    median:k=>quantile(rows.map(r=>r[k]),0.5),
    p95:k=>quantile(rows.map(r=>r[k]),0.95)};
}
if(typeof module!=='undefined') module.exports={paired,summary,quantile,rate};
