import { redirect } from "next/navigation";

import { auth } from "@/lib/auth";

import { ExplorationConsole } from "./exploration-console";

export default async function AdminExplorationPage() {
  const session = await auth();
  if (!session) {
    redirect("/login");
  }

  return <ExplorationConsole />;
}
