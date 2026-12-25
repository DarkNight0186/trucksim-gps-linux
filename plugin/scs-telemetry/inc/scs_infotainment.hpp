#ifndef SCS_INFOTAINMENT_HPP
#define SCS_INFOTAINMENT_HPP

void infotainment_attach();
void infotainment_frame_start();
void infotainment_truck_config();
bool infotainment_press_wanted(unsigned long long now);
void infotainment_press_sent(bool down, unsigned long long now);

#endif
