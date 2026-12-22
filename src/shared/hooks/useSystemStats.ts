import { useQuery } from "@tanstack/react-query";
import type { SystemStats } from "@/core/utils/system";
import { validateApiResponse, systemStatsSchema } from "@/lib/apiSchemas";

export function useSystemStats(enabled: boolean = true) {
	return useQuery<SystemStats>({
		queryKey: ["system-stats"],
		queryFn: async () => {
			const res = await fetch("/api/v1/system/stats");
			if (!res.ok) throw new Error("stats fetch failed");
			return validateApiResponse("/api/v1/system/stats", systemStatsSchema, await res.json());
		},
		enabled,
		refetchInterval: 30_000,
		refetchOnWindowFocus: true,
	}).data ?? { cpu: 0, ram: 0, ramText: "0/0GB" };
}
