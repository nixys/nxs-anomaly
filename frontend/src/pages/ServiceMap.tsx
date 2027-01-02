import { ActionIcon, Group, Select, Text } from '@mantine/core';
import { useElementSize, useMergedRef } from '@mantine/hooks';
import { IconAlertTriangle, IconArrowsMaximize, IconArrowRight, IconBox, IconMinus, IconPlus, IconSearch } from '@tabler/icons-react';
import { useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { components } from '../api/schema';
import { severityLevel, SEVERITY_COLOR } from '../domain/severity';
import { useSeverityLabel } from '../i18n/domain';
import './service-map.css';

type Service = components['schemas']['ServiceMapResult']['nodes'][number];
type Edge = { from: string; to: string; source: string };
type Point = { x: number; y: number };
type Props = {
  nodes: Service[];
  edges: Edge[];
  selected: string | null;
  onSelect: (id: string | null) => void;
  locale: string;
};

const cardWidth = 176, cardHeight = 88, column = 248, row = 116, margin = 36;

function reachable(start: string, links: Map<string, string[]>) {
  const found = new Set([start]);
  for (const id of found) {
    for (const next of links.get(id) ?? []) found.add(next);
  }
  return found;
}

function layout(nodes: Service[], edges: Edge[]) {
  const services = new Map(nodes.map((n) => [n.id, n]));
  const outgoing = new Map(nodes.map((n) => [n.id, [] as string[]]));
  const incoming = new Map(nodes.map((n) => [n.id, [] as string[]]));
  const links = edges.filter(({ from, to }) => services.has(from) && services.has(to));
  for (const { from, to } of links) {
    outgoing.get(from)!.push(to);
    incoming.get(to)!.push(from);
  }
  // Condense strongly connected components so a cycle occupies one column
  // without preventing the other dependencies from being laid out.
  const visited = new Set<string>();
  const finish: string[] = [];
  function visit(id: string) {
    if (visited.has(id)) return;
    visited.add(id);
    outgoing.get(id)!.forEach(visit);
    finish.push(id);
  }
  const ids = [...services.keys()].sort((a, b) =>
    services.get(b)!.incidents.length - services.get(a)!.incidents.length || a.localeCompare(b));
  ids.forEach(visit);
  const levels = new Map<string, number>();
  for (const start of finish.reverse()) {
    if (levels.has(start)) continue;
    const component = new Set([start]);
    let level = 0;
    for (const id of component) {
      for (const parent of incoming.get(id)!) {
        if (levels.has(parent)) level = Math.max(level, levels.get(parent)! + 1);
        else component.add(parent);
      }
    }
    for (const id of component) levels.set(id, level);
  }

  // Keep disconnected systems separate. Place standalone services in a grid.
  const positions = new Map<string, Point>();
  const standalone: string[] = [];
  // Only cycles need room for links around the sides of a column.
  const side = links.some(({ from, to }) => levels.get(from) === levels.get(to)) ? margin : 8;
  let top = margin, width = 0;
  function place(id: string, rank: number, y: number) {
    const x = side + column * rank;
    positions.set(id, { x, y });
    width = Math.max(width, x + cardWidth + side);
  }
  for (const start of ids) {
    if (positions.has(start)) continue;
    if (!incoming.get(start)!.length && !outgoing.get(start)!.length) {
      standalone.push(start);
      continue;
    }
    const group = new Set([start]);
    const columns = new Map<number, string[]>();
    for (const id of group) {
      const rank = levels.get(id)!;
      if (!columns.has(rank)) columns.set(rank, []);
      columns.get(rank)!.push(id);
      for (const other of [...outgoing.get(id)!, ...incoming.get(id)!]) group.add(other);
    }
    const height = Math.max(...[...columns.values()].map((c) => c.length));
    // Longer links pass through the gutters between rows. With only
    // adjacent links we can center odd/even branches exactly.
    const skips = [...group].some((id) => outgoing.get(id)!.some((next) => levels.get(next)! - levels.get(id)! > 1));
    for (const [rank, items] of columns) {
      const offset = (height - items.length) / 2;
      items.forEach((id, i) => place(id, rank, top + (i + (skips ? Math.floor(offset) : offset)) * row));
    }
    top += height * row;
  }
  const across = Math.min(6, Math.ceil(Math.sqrt(standalone.length / 2)));
  standalone.forEach((id, i) => place(id, i % across, top + Math.floor(i / across) * row));
  if (standalone.length) top += Math.ceil(standalone.length / across) * row;
  return { positions, services, links, outgoing, incoming, width, height: top - row + cardHeight + margin };
}

function route(a: Point, b: Point, index: number) {
  const start = a.x + cardWidth, y = a.y + cardHeight / 2, end = b.y + cardHeight / 2;
  if (a === b) return `M${start} ${y - 14} c38 -16 38 44 3 28`;
  if (a.x === b.x) {
    const right = a.y < b.y;
    const x = right ? start : a.x, dx = right ? 36 : -36;
    return `M${x} ${y} C${x + dx} ${y} ${x + dx} ${end} ${x + Math.sign(dx) * 3} ${end}`;
  }
  if (b.x - a.x > column) {
    const gap = 14 + (index % 5) * 5;
    const lane = a.y - gap;
    return `M${start} ${y - 12} h${gap} V${lane} H${b.x - gap} V${end - 12} H${b.x - 3}`;
  }
  return `M${start} ${y} C${start + 38} ${y} ${b.x - 38} ${end} ${b.x - 3} ${end}`;
}

export function ServiceMap({ nodes, edges, selected, onSelect, locale }: Props) {
  const severityLabel = useSeverityLabel();
  const ru = locale.startsWith('ru');
  const graph = useMemo(() => layout(nodes, edges), [nodes, edges]);
  const active = selected ? graph.positions.get(selected) : undefined;
  const dependencies = selected ? reachable(selected, graph.outgoing) : new Set<string>();
  const consumers = selected ? reachable(selected, graph.incoming) : new Set<string>();
  const id = useId();
  const viewport = useRef<HTMLDivElement>(null);
  const drag = useRef<Point | null>(null);
  const { ref, width, height } = useElementSize<HTMLDivElement>();
  const containerRef = useMergedRef(viewport, ref);
  const [zoom, setZoom] = useState<number | null>(null);
  const fit = width && height ? Math.min(width / graph.width, height / graph.height, 1) : 1;
  const scale = zoom ?? Math.max(0.82, fit);
  const center = useRef<Point | null>(null);

  function changeZoom(next: number) {
    const box = viewport.current!;
    center.current = {
      x: Math.min(graph.width / 2, box.clientWidth / (2 * scale)) + box.scrollLeft / scale,
      y: Math.min(graph.height / 2, box.clientHeight / (2 * scale)) + box.scrollTop / scale,
    };
    setZoom(next);
  }
  useLayoutEffect(() => {
    const box = viewport.current;
    if (!box) return;
    const point = center.current ?? (active && { x: active.x + cardWidth / 2, y: active.y + cardHeight / 2 });
    center.current = null;
    if (!point) return;
    box.scrollLeft = point.x * scale - box.clientWidth / 2;
    box.scrollTop = point.y * scale - box.clientHeight / 2;
  }, [scale, active?.x, active?.y, width, height]);

  if (!nodes.length) return <Text c="dimmed" size="sm">{ru ? 'Нет сервисов для отображения' : 'No services to display'}</Text>;
  const search = ru ? 'Найти сервис' : 'Find a service';
  const upstream = ru ? 'Зависимости' : 'Dependencies';
  const downstream = ru ? 'Зависимые сервисы' : 'Dependent services';
  const incident = ru ? 'Инциденты' : 'Incidents';
  const controls = [
    { label: ru ? 'Уменьшить' : 'Zoom out', icon: IconMinus, run: () => changeZoom(Math.max(fit * 0.8, scale / 1.3)), disabled: scale <= fit * 0.8 },
    { label: ru ? 'Увеличить' : 'Zoom in', icon: IconPlus, run: () => changeZoom(Math.min(2, scale * 1.3)), disabled: scale >= 2 },
    { label: ru ? 'Вместить карту' : 'Fit map', icon: IconArrowsMaximize, run: () => setZoom(fit) },
  ];
  const choose = (value: string | null) => {
    if (value && scale < 0.8) setZoom(1);
    onSelect(value);
  };

  return (
    <section className="nxs-map" aria-label={ru ? 'Карта зависимостей сервисов' : 'Service dependency map'}>
      <Group gap="xs" p="sm" justify="space-between">
        <Select
          aria-label={search} placeholder={search} searchable clearable size="sm" leftSection={<IconSearch size={16} />}
          nothingFoundMessage={ru ? 'Сервис не найден' : 'No matching service'}
          clearButtonProps={{ 'aria-label': ru ? 'Сбросить выбор' : 'Clear selection' }}
          data={nodes.map((n) => ({ value: n.id, label: n.name }))} value={selected} onChange={choose}
          style={{ flex: '1 1 155px', minWidth: 0 }}
        />
        <Group gap={4}>
          <Text size="xs" c="dimmed" mr={4}>{Math.max(1, Math.round(scale * 100))}%</Text>
          {controls.map(({ label, icon: Icon, run, disabled }) => (
            <ActionIcon key={label} type="button" size="lg" variant="default" aria-label={label} title={label} onClick={run} disabled={disabled}>
              <Icon size={17} />
            </ActionIcon>
          ))}
        </Group>
      </Group>
      <div
        ref={containerRef} className="nxs-map-view" tabIndex={0} role="group"
        aria-label={ru ? 'Карта. Перемещайте мышью или стрелками' : 'Map. Drag or use arrow keys to pan'}
        onKeyDown={(ev) => { if (ev.key === 'Escape') onSelect(null); }}
        onPointerDown={(ev) => {
          if (ev.pointerType !== 'mouse' || ev.button !== 0 || (ev.target as Element).closest('button')) return;
          const el = ev.currentTarget;
          drag.current = { x: el.scrollLeft + ev.clientX, y: el.scrollTop + ev.clientY };
          el.setPointerCapture(ev.pointerId);
        }}
        onPointerMove={(ev) => {
          if (!drag.current) return;
          ev.currentTarget.scrollLeft = drag.current.x - ev.clientX;
          ev.currentTarget.scrollTop = drag.current.y - ev.clientY;
        }}
        onLostPointerCapture={() => { drag.current = null; }}
      >
        <div style={{ width: graph.width * scale, height: graph.height * scale, flex: 'none', margin: 'auto', overflow: 'hidden' }}>
          <div style={{ width: graph.width, height: graph.height, transform: `scale(${scale})`, transformOrigin: 'top left' }}>
            <svg width={graph.width} height={graph.height} aria-hidden="true">
              <defs>
                {['base', 'up', 'down', 'cycle'].map((tone) => (
                  <marker id={id + tone} key={tone} markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto" markerUnits="userSpaceOnUse">
                    <path d="M0 0 L8 4 L0 8 Z" fill={`var(--map-${tone})`} />
                  </marker>
                ))}
              </defs>
              {graph.links.map(({ from, to, source }, i) => {
                const a = graph.positions.get(from)!, b = graph.positions.get(to)!;
                const up = dependencies.has(from), down = consumers.has(to);
                const tone = a.x === b.x ? 'cycle' : up ? 'up' : down ? 'down' : 'base';
                return <path key={i} d={route(a, b, i)} stroke={`var(--map-${tone})`} fill="none" strokeWidth={up || down ? 2.5 : 1.7}
                  opacity={!active || up || down ? 1 : 0.3} markerEnd={`url(#${id + tone})`}>
                  <title>{graph.services.get(from)!.name} → {graph.services.get(to)!.name} · {source}</title>
                </path>;
              })}
            </svg>
            {[...graph.positions].map(([key, { x, y }]) => {
              const node = graph.services.get(key)!;
              const up = dependencies.has(key), down = consumers.has(key);
              const tone = !active ? 'base' : key === selected ? 'selected' : up && down ? 'cycle' : up ? 'up' : down ? 'down' : 'other';
              const list = (links: Map<string, string[]>) => links.get(key)!.map((n) => graph.services.get(n)!.name).join(', ') || '—';
              const highest = node.active?.groups[0]?.severity;
              const level = severityLevel(highest);
              const color = level ? SEVERITY_COLOR[level] : node.active?.count ? 'gray' : 'teal';
              const details = `${node.name}\n${upstream} · ${list(graph.outgoing)}\n${downstream} · ${list(graph.incoming)}`;
              return (
                <button key={key} type="button" className="nxs-map-node" data-tone={tone}
                  style={{ left: x, top: y, width: cardWidth, height: cardHeight }}
                  aria-pressed={key === selected} aria-description={details} title={details}
                  onClick={() => choose(key === selected && scale >= 0.8 ? null : key)}>
                  <strong>{node.name}</strong>
                  <span>
                    <IconBox size={14} />{ru ? 'Интеграции' : 'Integrations'} · {node.integrations.length}
                    {node.incidents.length > 0 && <b aria-label={incident + ' ' + node.incidents.length}><IconAlertTriangle size={14} />{node.incidents.length}</b>}
                  </span>
                  {node.active && (
                    <span className="nxs-map-alerts">
                      <i style={{ background: `var(--mantine-color-${color}-6)` }} />
                      {node.active.count ? <strong>
                        {ru ? 'Группы' : 'Groups'} · {node.active.count} · {severityLabel(level || highest) || '—'}
                      </strong> : (ru ? 'Нет активных групп' : 'No active groups')}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        </div>
      </div>
      <Group px="sm" py="xs" gap="sm" className="nxs-map-key" aria-live="polite">
        <span><IconArrowRight size={16} />{ru ? 'Зависит от' : 'Depends on'}</span>
        {active && <>
          <span><i style={{ background: 'var(--map-up)' }} />{upstream} · {dependencies.size - 1}</span>
          <span><i style={{ background: 'var(--map-down)' }} />{downstream} · {consumers.size - 1}</span>
        </>}
        {graph.links.some(({ from, to }) => graph.positions.get(from)!.x === graph.positions.get(to)!.x) &&
          <span><i style={{ background: 'var(--map-cycle)' }} />{ru ? 'Цикл' : 'Cycle'}</span>}
        <span><IconAlertTriangle size={15} color="var(--map-incident)" />{incident}</span>
      </Group>
    </section>
  );
}
