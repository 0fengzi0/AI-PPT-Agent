export const DEFAULT_MAX_RETRIES = 3;
export const MAX_TASK_RETRIES = 10;

export function newTaskLimits(maxRequests: number, maxImages: number) {
  return { maxRequests, maxImages, maxRetries: DEFAULT_MAX_RETRIES };
}

export function retryConfirmationRequired(task: { steps?: Array<{ status?: string }> }) {
  return task.steps?.some(step => step.status === 'outcome_unknown') ?? false;
}
