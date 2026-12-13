import { notFound } from "next/navigation";

// An address in the signed-in app that matches no page: the app's own 404
// (../not-found.tsx), inside the app's shell, not the public website's.
export default function UnknownAppPage() {
  notFound();
}
