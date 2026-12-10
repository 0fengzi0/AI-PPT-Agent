// Replaced by build.mjs; an unbundled development session has no injected value.
declare const __APP_BUILD_VERSION__: string | undefined;
const injectedVersion = typeof __APP_BUILD_VERSION__ === 'string' ? __APP_BUILD_VERSION__ : '';
export const APP_VERSION = /^V[0-9]{6}_[0-9]{4}(?:0[1-9]|[1-9][0-9])$/.test(injectedVersion) ? injectedVersion : '开发版';

/** The same display string used by Settings, suitable for editor/nav labels. */
export function getAppVersion(): string {
  return APP_VERSION;
}
