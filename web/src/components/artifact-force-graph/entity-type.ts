export function getGraphEntityType(type?: string) {
  return (typeof type === 'string' && type.trim().toLowerCase()) || 'other';
}

export function getWikiEntitySubtype(page: {
  page_type?: string;
  slug: string;
}) {
  if (getGraphEntityType(page.page_type) !== 'entity') return;
  // Entity pages use entity/<type>/<name>; slug omits the page-type prefix.
  const separator = page.slug.indexOf('/');
  if (separator > 0) return getGraphEntityType(page.slug.slice(0, separator));
}
