import { useOptionalAuth } from '../auth/AuthProvider';
import { taskEvidence } from './pilotTask';
import { useState } from 'react';
import { Alert, Button, Group, Select, Stack, Text, Textarea, TextInput } from '@mantine/core';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useI18n } from '../i18n/I18nProvider';
import { ReferenceSelect } from '../components/ReferenceSelect';

export type Review = components['schemas']['IncidentReview'];
type Task = components['schemas']['ReviewTask'];
type Incident = components['schemas']['Incident'];
const path = '/api/v1/incidents';
export const overdue = (task: Task) => task.status === 'open' && Date.parse(task.due) < Date.now();

export function reviewMarkdown(review: Review) {
  // Indent every line as literal text, including user-entered Markdown and HTML.
  return JSON.stringify(review, null, 2).split('\n').map((line) => '    ' + line).join('\n');
}

function exportReview(r: Review) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([reviewMarkdown(r)], { type: 'text/markdown' }));
  a.download = r.incident_id + '-v' + r.revision + '.md';
  a.click();
  URL.revokeObjectURL(a.href);
}

export function IncidentReview({ incident, review, reminders, canEdit }: {
  incident: Incident; review?: Review; reminders: string[]; canEdit: boolean;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const [form, setForm] = useState({
    cause: review?.cause ?? '', impact: review?.impact ?? '', response: review?.response ?? '', notes: review?.notes ?? '',
  });
  const [reason, setReason] = useState('');
  const [task, setTask] = useState<Partial<Task>>({});
  const impact = useOptionalAuth()?.identity?.business_impact;
  const [invalidPilot, setInvalidPilot] = useState(false);
  const [evidence, setEvidence] = useState('');
  const base = { team_id: incident.team_id, id: incident.id };
  const reload = () => client.invalidateQueries({ queryKey: ['incidents', incident.team_id] });
  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.post(path, {
      ...base, revision: incident.revision, review_revision: review?.revision ?? 0, ...body,
    }),
    onSuccess: reload,
  });
  const download = useMutation({
    mutationFn: (revision: number) => api.get<{reviews: Review[]}>(path, { ...base, reviews: true, review_revision: revision }),
    onSuccess: ({reviews}) => { if (reviews?.length === 1) exportReview(reviews[0]); },
  });
  const send = (action: string, extra = {}) => save.mutate({ action: 'review_' + action, ...extra });
  const status = review?.status;
  const dirty = Object.entries(form).some(([k,v]) => v !== (review?.[k as keyof typeof form] ?? ''));
  const editableTasks = canEdit && !dirty && (status === 'approved' || status === 'draft');
  return (
    <Stack gap="xs">
      <Text fw={600}>{t('pm.heading')} · {status ? t(status === 'draft' ? 'pm.saved' : `pm.${status}`) : t('pm.pending')}</Text>
      {(save.error || download.error) && <Alert color="red">{(save.error || download.error)?.message}
        <Button variant="subtle" onClick={() => reload()}>{t('pm.reload')}</Button>
      </Alert>}
      {review && <>
        <Text size="sm">v{review.revision} · {review.at} · {review.author} · {review.reviewer} · {review.editor}</Text>
        {review.reason && <Text>{review.reason}</Text>}
        <Select label={t('pm.version')} value={null} disabled={download.isPending}
          data={Array.from({ length: review.revision }, (_, i) => String(review.revision - i))}
          onChange={(v) => { if (v) download.mutate(Number(v)); }} placeholder="Markdown" />
        {review.timeline.map((item, i) => <Text key={i} size="xs" c={item.action.startsWith('missing_') ? 'orange' : undefined}>
          {item.at} · {item.action} · {item.source} {item.episode_id} {item.actor}
        </Text>)}
      </>}
      {(Object.keys(form) as (keyof typeof form)[]).map((field) => (
        <Textarea key={field} label={t(`pm.${field}`)} readOnly={!canEdit} value={form[field]}
          onChange={(e) => setForm({ ...form, [field]: e.currentTarget.value })} />
      ))}
      {canEdit && <Group>
        <Button disabled={save.isPending} onClick={() => send('draft', form)}>{t('pm.draft')}</Button>
        {status === 'draft' && <Button disabled={dirty || save.isPending} onClick={() => send('submit')}>{t('pm.submit')}</Button>}
        {status === 'submitted' && <Button disabled={dirty || save.isPending} onClick={() => send('sign')}>{t('pm.sign')}</Button>}
        {status === 'reviewed' && <Button disabled={dirty || save.isPending} onClick={() => send('approve')}>{t('pm.approve')}</Button>}
        {(!review || status === 'draft') && <>
          <TextInput label={t('pm.reason')} value={reason} onChange={(e) => setReason(e.currentTarget.value)} />
          <Button disabled={dirty || save.isPending || !reason.trim()} onClick={() => send('skip', { reason })}>{t('pm.skip')}</Button>
        </>}
      </Group>}
      {review?.tasks.map((row) => (
        <Stack gap="xs" key={row.id}>
          <Text fw={600}>{row.title} · {row.owner} · {row.link}</Text>
          <Text>{t('pm.by')} {row.assign_by} · {t('pm.due')} {row.due}</Text>
          {Date.parse(row.assigned) > Date.parse(row.assign_by) && <Text c="orange">{t('pm.assignedLate')}</Text>}
          {overdue(row) && <Text c="red">{t('pm.late')}</Text>}
          {reminders.includes(row.id) && <Alert>{t('pm.remind')}</Alert>}
          {row.evidence && <Text style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{row.evidence}</Text>}
          {editableTasks && (row.status === 'done'
            ? <Button disabled={save.isPending} onClick={() => send('task', { task_action: 'reopen', task_id: row.id })}>{t('pm.reopen')}</Button>
            : <Button onClick={() => { setTask(row); setEvidence(''); setInvalidPilot(false); }}>{t('pm.edit')}</Button>)}
        </Stack>
      ))}
      {editableTasks && <>
        <TextInput label={t('pm.task')} value={task.title ?? ''} onChange={(e) => setTask({ ...task, title: e.currentTarget.value })} />
        <ReferenceSelect resource="users" label={t('pm.owner')} value={task.owner ?? null}
          onChange={(owner) => setTask({ ...task, owner: owner ?? '' })} />
        <TextInput label={t('pm.link')} value={task.link ?? ''} onChange={(e) => setTask({ ...task, link: e.currentTarget.value })} />
        {(['assign_by','due'] as const).map((field) => (
          <TextInput key={field} type="datetime-local" step={1} label={t(field === 'due' ? 'pm.due' : 'pm.by')}
            value={task[field]?.slice(0,19) ?? ''} onChange={(e) => {
              const iso = e.currentTarget.value;
              setTask({ ...task, [field]: iso ? new Date(iso + 'Z').toISOString() : '' });
            }} />
        ))}
        <Button disabled={save.isPending} onClick={() => send('task', { task_action: 'assign', task_id: task.id,
          task_title: task.title, link: task.link, owner: task.owner, due: task.due, assign_by: task.assign_by })}>{t('pm.assign')}</Button>
        {task.id && <>
          {impact && <>
            <a target="_blank" rel="noopener noreferrer" href={'/business-impact?team_id=' + encodeURIComponent(incident.team_id)}>
              {t('history.compare')}
            </a>
            <label>{t('pm.pilot')} <input key={task.id} type="file" accept=".json" disabled={!!evidence || save.isPending}
              onChange={async event => {
                const input = event.currentTarget;
                const file = input.files?.[0];
                if (!file) return;
                input.value = '';
                try {
                  const value = taskEvidence(await file.text(), incident.team_id);
                  if (input.isConnected) { setEvidence(old => old || value); setInvalidPilot(false); }
                } catch { if (input.isConnected) setInvalidPilot(true); }
              }} /></label>
            {invalidPilot && <Alert color="red">{t('pm.badPilot')}</Alert>}
          </>}
          <Textarea autosize maxRows={14} label={t('pm.evidence')} value={evidence} onChange={(e) => setEvidence(e.currentTarget.value)} />
          <Button disabled={save.isPending || !evidence.trim()} onClick={() => send('task', { task_action: 'complete',
            task_id: task.id, evidence })}>{t('pm.complete')}</Button>
        </>}
      </>}
    </Stack>
  );
}
