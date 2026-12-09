package portal

// 账号对接方式的默认值：把现有宿主建号流程里那套字段整理动作，改成
// 使用中性的常用字段名、由用户可改的一份规则，不在代码里写死任何宿主的
// 部门 ID、角色码或菜单名。宿主拿到用户信息表后自行补自己的落库配置。
const DefaultAccountRule = `function account(ctx) {
  var id = ctx.identity || {};
  var name = id.username || '';
  var display = id.display_name || id.realname || name || '';
  var out = {
    username: name,
    display_name: display,
    source: 'external-portal',
    status: 'active',
    portal: ctx.portal || '',
    account_scene: ctx.account_scene || ''
  };
  if (id.org_code) { out.org_code = id.org_code; }
  if (id.org_name) { out.org_name = id.org_name; }
  if (id.email) { out.email = id.email; }
  if (id.external_id) { out.external_id = id.external_id; }
  if (id.depart_ids) {
    var parts = String(id.depart_ids).split(',');
    var ids = [];
    for (var i = 0; i < parts.length; i++) {
      var part = parts[i].replace(/^\s+|\s+$/g, '');
      if (part) { ids.push(part); }
    }
    out.department_ids = ids;
  }
  if (id.roles) {
    out.roles = (typeof id.roles === 'string') ? [id.roles] : id.roles;
  }
  return out;
}`

// DefaultAccountMapping 是 mapped 档的字段对照表：键是用户信息表字段名，
// 值是从验真身份字段取值的来源名，或 "固定值::xxx" 形式的常量。
const DefaultAccountMapping = `{
  "username": "username",
  "display_name": "display_name",
  "org_code": "org_code",
  "org_name": "org_name",
  "department_ids": "depart_ids",
  "roles": "roles",
  "portal": "portal",
  "source": "固定值::external-portal",
  "status": "固定值::active"
}`
