"use client";

import { useAuth } from "@clerk/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type { Routine } from "@/lib/auth-types";

export function useRoutines() {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["routines"],
    enabled: Boolean(isLoaded && isSignedIn),
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<{ routines: Routine[] }>("/v1/routines", { token });
    },
  });
}

function useRoutineMutation<TInput>(
  path: (input: TInput) => string,
  method: "POST" | "DELETE",
  body: (input: TInput) => unknown,
) {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: TInput) => {
      const token = await getToken();
      return apiRequest<{ routines: Routine[] }>(path(input), {
        method,
        token,
        body: method === "DELETE" ? undefined : JSON.stringify(body(input)),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["routines"], data);
      void queryClient.invalidateQueries({ queryKey: ["routines"] });
    },
  });
}

export function useSetRoutineStatus() {
  return useRoutineMutation<{ id: string; status: "active" | "paused" }>(
    (input) => `/v1/routines/${input.id}/status`,
    "POST",
    (input) => ({ status: input.status }),
  );
}

export function useRunRoutine() {
  return useRoutineMutation<{ id: string }>(
    (input) => `/v1/routines/${input.id}/run`,
    "POST",
    () => ({}),
  );
}

export function useDeleteRoutine() {
  return useRoutineMutation<{ id: string }>(
    (input) => `/v1/routines/${input.id}`,
    "DELETE",
    () => ({}),
  );
}
