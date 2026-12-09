import type { PortalView } from './types';

/**
 * 是否尚未联调、仅保留编辑入口。联调状态由后端实例字段 tested 决定：
 * 服务端保存后前端按新值刷新，不再内置实例名名单。
 */
export const isPortalUntested = (portal: PortalView): boolean => !portal.tested;

/** 已联调实例在前，未联调实例统一排到最后；同组内保持后端返回顺序。 */
export const sortPortalsForNav = (portals: PortalView[]): PortalView[] => {
  const tested: PortalView[] = [];
  const untested: PortalView[] = [];
  portals.forEach((portal) => {
    (isPortalUntested(portal) ? untested : tested).push(portal);
  });
  return [...tested, ...untested];
};
