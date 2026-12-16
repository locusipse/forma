import { Handle, Position, type NodeProps } from "@xyflow/react";
import type { FlowData } from "./arch";

const centre = { top: "50%", left: "50%", transform: "translate(-50%, -50%)" };

/** A box, a circle or a lane of the architecture screens. */
export function ArchNodeView({ data }: NodeProps) {
  const v = (data as FlowData).v;
  if (v.shape === "lane") return <div className="fv-lane-label">{v.label}</div>;
  const badge = v.inside && (
    <div className={`fv-badge fv-badge-${v.inside.class}`} title={v.inside.title}>
      {v.inside.text}
    </div>
  );
  const failedBefore = v.staleFail && (
    <div className="fv-badge fv-badge-failed-before" title={v.staleFail.title}>
      {v.staleFail.text}
    </div>
  );
  if (v.shape === "circle") {
    return (
      <>
        {badge}
        {failedBefore}
        <Handle type="target" position={Position.Top} style={centre} />
        <Handle type="source" position={Position.Top} style={centre} />
        <div className="fv-circle-label" title={`${v.label} (${v.kind})`}>
          {v.label}
        </div>
      </>
    );
  }
  return (
    <>
      <Handle type="target" position={Position.Top} />
      {badge}
      {failedBefore}
      <div className="fv-label">{v.label}</div>
      <div className="fv-sub">{v.sub}</div>
      <Handle type="source" position={Position.Bottom} />
    </>
  );
}
