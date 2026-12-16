#import <AppKit/AppKit.h>
#include <libproc.h>
#include <mach/mach_time.h>
#include <sys/resource.h>

int launched(int pid) {
  @autoreleasepool {
    return [NSRunningApplication runningApplicationWithProcessIdentifier:pid]
        .finishedLaunching;
  }
}

int sample(int pid, uint64_t *values) {
  struct rusage_info_v6 info;
  if (proc_pid_rusage(pid, RUSAGE_INFO_V6, (rusage_info_t *)&info))
    return -1;
  mach_timebase_info_data_t clock;
  mach_timebase_info(&clock);
  values[0] = info.ri_phys_footprint;
  values[1] =
      (info.ri_user_time + info.ri_system_time) * clock.numer / clock.denom;
  values[2] = info.ri_energy_nj;
  return 0;
}
