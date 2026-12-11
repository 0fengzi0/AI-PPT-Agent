export interface TaskSummary {
  id: string;
  projectId: string;
  kind: string;
  status: string;
}

const active = new Set(['queued', 'running']);
const terminal = new Set(['succeeded', 'failed', 'cancelled', 'interrupted']);

/** Observe transitions only: opening old results must never announce completion. */
export class TaskMonitor {
  private tasks = new Map<string, TaskSummary>();

  track(task: TaskSummary) {
    this.tasks.set(task.id, task);
  }

  update(tasks: TaskSummary[]): TaskSummary[] {
    const finished: TaskSummary[] = [];
    for (const task of tasks) {
      const previous = this.tasks.get(task.id);
      this.tasks.set(task.id, task);
      if (previous && active.has(previous.status) && terminal.has(task.status)) finished.push(task);
    }
    return finished;
  }

  pendingProjects() {
    return [...new Set([...this.tasks.values()].filter(task => active.has(task.status)).map(task => task.projectId))];
  }

  forgetProject(projectId: string) {
    for (const [id, task] of this.tasks) if (task.projectId === projectId) this.tasks.delete(id);
  }
}

const names: Record<string, string> = {
  outline: '内容大纲', generate: '逐页生成与重建', edit: 'AI 修改',
  reference: '参考图生成', reconstruct: '单页图片重建', template: '模板分析',
  review: 'AI 当前页质检',
  'import-pptx': 'PPTX 导入',
};

export function taskOutcome(task: TaskSummary) {
  const name = names[task.kind] ?? '创作任务';
  if (task.status === 'succeeded') return {message: name + '已完成', error: false, action: '查看结果'};
  if (task.status === 'failed') return {message: name + '未完成，可重试未完成步骤', error: true, action: '查看任务'};
  if (task.status === 'interrupted') return {message: name + '已中断，可重试未完成步骤', error: true, action: '查看任务'};
  return {message: name + '已取消', error: false, action: '查看任务'};
}
