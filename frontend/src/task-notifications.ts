import {invoke, onTaskStarted} from './bridge/client';
import {notify, run} from './ui';
import {TaskMonitor, taskOutcome, TaskSummary} from './task-monitor';
import './task-notifications.css';

/** One app-wide watcher survives route changes and includes explicitly started tasks. */
export function startTaskNotifications(openTasks: (projectId: string) => Promise<void>) {
  const monitor = new TaskMonitor();
  const discover = new Set<string>();
  const generations = new Map<string, number>();
  let timer = 0, polling = false, disposed = false;

  function schedule(delay = 2500) {
    window.clearTimeout(timer);
    if (!disposed) timer = window.setTimeout(() => void poll(), delay);
  }

  async function poll() {
    if (disposed || polling) return;
    polling = true;
    const projects = new Set([...discover, ...monitor.pendingProjects()]);
    try {
      await Promise.all([...projects].map(async projectId => {
        const generation = generations.get(projectId) ?? 0;
        try {
          const tasks = await invoke<TaskSummary[]>('Run.List', {projectId});
          if (disposed || generation !== (generations.get(projectId) ?? 0)) return;
          discover.delete(projectId);
          for (const task of monitor.update(tasks)) {
            const outcome = taskOutcome(task);
            notify(outcome.message, outcome.error, {label: outcome.action, action: () => run(() => openTasks(task.projectId))});
          }
        } catch (error) {
          if (/PROJECT_NOT_FOUND|PROJECT_UNAVAILABLE/.test(String(error))) {
            discover.delete(projectId);
            monitor.forgetProject(projectId);
          }
        }
      }));
    } finally {
      polling = false;
      if (!disposed && (discover.size || monitor.pendingProjects().length)) schedule();
    }
  }

  const unsubscribe = onTaskStarted(task => {
    monitor.track(task);
    generations.set(task.projectId, (generations.get(task.projectId) ?? 0) + 1);
    schedule(0);
  });

  return {
    watchProject(projectId: string) { discover.add(projectId); schedule(0); },
    dispose() { disposed = true; window.clearTimeout(timer); unsubscribe(); },
  };
}
