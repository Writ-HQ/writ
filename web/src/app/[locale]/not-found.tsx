import { NotFoundPage } from "@/components/not-found/not-found-page";

// What notFound() shows anywhere on the public website, and what an
// address that matches no page shows ([...rest]/page.tsx).
export default function NotFound() {
  return <NotFoundPage />;
}
