import { type ArtifactGraphLink } from './types';

export function paintConnectionArrows(
  { source, target, connection }: ArtifactGraphLink,
  ctx: CanvasRenderingContext2D,
  scale: number,
  color: string,
) {
  if (typeof source !== 'object' || typeof target !== 'object') return;
  const { x: sx, y: sy } = source;
  const { x: tx, y: ty } = target;
  if (sx == null || sy == null || tx == null || ty == null) return;
  const dx = tx - sx;
  const dy = ty - sy;
  const length = Math.hypot(dx, dy);
  if (!length) return;

  const arrowLength = Math.min(7 / scale, length * 0.16);
  const alongX = (dx / length) * arrowLength;
  const alongY = (dy / length) * arrowLength;
  ctx.save();
  ctx.beginPath();
  const drawArrow = (position: number, direction: number) => {
    const x = sx + dx * position;
    const y = sy + dy * position;
    const backX = x - alongX * direction;
    const backY = y - alongY * direction;
    ctx.moveTo(backX - alongY * 0.35, backY + alongX * 0.35);
    ctx.lineTo(x, y);
    ctx.lineTo(backX + alongY * 0.35, backY - alongX * 0.35);
  };
  drawArrow(0.78, 1);
  if (connection.bidirectional) drawArrow(0.22, -1);
  ctx.strokeStyle = color;
  ctx.lineWidth = 1 / scale;
  ctx.stroke();
  ctx.restore();
}
