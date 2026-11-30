import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load: PageLoad = ({ params, url }) => {
  redirect(308, `/documents/${encodeURIComponent(params.id)}${url.search}${url.hash}`);
};
