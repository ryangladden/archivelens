import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = ({ params, url }) => {
  throw redirect(308, `/persons/${encodeURIComponent(params.id)}${url.search}${url.hash}`);
};
