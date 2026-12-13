import { notFound } from "next/navigation";

// Any address under a language that matches no page: the site's own 404
// (../not-found.tsx), in the visitor's language, instead of Next.js's.
export default function UnknownPage() {
  notFound();
}
