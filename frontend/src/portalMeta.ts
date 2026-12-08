import type { PortalView } from './types';

/**
 * 尚未联调、仅登记占位的实例：左栏与清单里排到最后并禁用进入入口。
 *
 * 这些实例的验真地址/令牌口径还没在真实门户上跑通，进去只会看到旧页面或报错，
 * 用户容易误以为"切不回去"。保留「编辑」入口，方便补完配置后再解除。
 * 联调通过后从常量里删掉即可；不要依赖 enabled=false 判断，启用状态是给运行期用的。
 */
export const UNTESTED_PORTAL_NAMES = new Set([
  'jeecg-3.8.3-dataportal',
  'ruoyi-3.9.2-getinfo',
]);

export const isPortalUntested = (name: string): boolean => UNTESTED_PORTAL_NAMES.has(name);

/** 已联调实例在前，未测试实例统一排到最后；同组内保持后端返回顺序。 */
export const sortPortalsForNav = (portals: PortalView[]): PortalView[] => {
  const tested: PortalView[] = [];
  const untested: PortalView[] = [];
  portals.forEach((portal) => {
    (isPortalUntested(portal.name) ? untested : tested).push(portal);
  });
  return [...tested, ...untested];
};
